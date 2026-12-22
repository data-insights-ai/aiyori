// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/trust"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Rounds is how one run calls the model, an answer's or a slash
// command's: each round streams text and may call the run's tools; the
// results go back in the next call, until the model answers without a
// call, a call waits for the person, or the run ends. Each round is paid
// as the Writer reports it, its estimate when it was stopped; they add
// up. Rounds is the run's configuration, which no round changes; how far
// the run got is its RunState (Start).
type Rounds struct {
	Writer runs.Writer
	Limits runs.Limits
	Now    func() time.Time
	Log    assistant.Audit
	// Logger takes what fails beside the run, as a policy read; nil for
	// the default (assistant.LogOr).
	Logger *slog.Logger
	Chain  runs.Chain
	Tools  map[string]tools.Tool
	// Run names who acted for whom, for the audit; target is what the
	// run writes (the answer, or the channel of a command).
	Run    runs.Run
	Target string
	// Store keeps the text so far; an error stops the call, which Cancel
	// ends.
	Store  func(ctx context.Context, text string) error
	Cancel context.CancelFunc
	// Uses count the calls trust rules let run, for their rate caps; nil
	// counts none.
	Uses runs.TrustUses
	// Asking is the text the person asked with (the message, a command's
	// arguments), their own words the destination check and the judge
	// read (trust.Words). Foreign names what of the run's context they did
	// not write (reading.Material.Foreign): its calls are tainted from the
	// first unless they send only the person's words (looping.taint).
	Asking  string
	Foreign []string
	// Read is what the run read before its first round
	// (reading.Material.Read): with the tool results so far, the material
	// propose_entries hands the record, which checks entries for foreign
	// input against it (docs/explanation/documents-and-polls.md).
	Read []memory.Material
	// The rest is an answer's; a command leaves it zero. asked is who asked
	// for the answer; canAsk says a call may wait for its person, else a
	// rule that asks for a confirmation refuses the call; step shows a
	// tool the run uses on its answer, and a step that cannot be shown is
	// only missing.
	asked  chat.Asking
	canAsk bool
	step   func(ctx context.Context, s chat.AnswerStep)
}

// RunState is how far one run's rounds got: the call with the rounds so
// far, the text and usage of every round, and what the limits count.
type RunState struct {
	Call runs.Call
	// Text is the answer so far, of every round.
	Text  strings.Builder
	Usage runs.Usage
	// flushed is when the text was last stored (Rounds.Store).
	flushed time.Time
	used    int // tool calls so far
	// loaded are the tools loaded on demand in the rounds before this one,
	// which a call may name (load).
	loaded []string
	// loaders are the calls of find_tools and load_tools so far, which
	// used does not count (tools.MaxLoaderCalls); inRound is the round so
	// far, whose loads a load_tools call after them sees.
	loaders int
	inRound runs.Turn
	// streak is how many calls the judge denied in a row in this answer
	// (trust.Guard), kept with each round (runs.Turn.JudgeStreak).
	streak int
	// granted is the confirmation the run resumes after when it records the
	// person's yes to a script reading the run's channel; zero otherwise.
	granted uuid.UUID
	// yes is the confirmation the run resumes after with the person's yes;
	// zero otherwise.
	yes uuid.UUID
	// decidedBy is who decided the call the run resumes with
	// (trust.Trace.DecidedBy).
	decidedBy string
	// reply is the person's answer to the question (ask_person) the run
	// resumes after; empty otherwise.
	reply string
}

// Start is the state of a run of r that begins with call.
func (r *Rounds) Start(call runs.Call) *RunState {
	return &RunState{Call: call, flushed: r.Now()}
}

// Loop runs s's rounds (looping.loop).
func (r *Rounds) Loop(ctx, runCtx context.Context, s *RunState) Ending {
	return (&looping{Rounds: r, RunState: s}).loop(ctx, runCtx)
}

// looping is one run going through its rounds: its configuration and its
// state, which every step of a round reads.
type looping struct {
	*Rounds
	*RunState
}

// Ending is how rounds ended: the model's call failed, a write of the
// text was refused, a call waits for its person, or none of these, when
// the answer is the text.
type Ending struct {
	Failed  error
	Refused error
	wait    *pending
}

// pending is a call a rule asks the person to confirm, with the rounds
// so far, the last ending with it.
type pending struct {
	call  runs.ToolCall
	used  usedCall
	turns []runs.Turn
}

// loop runs the rounds. A model that calls a tool after it was told it
// may not has those calls refused (resultTooMany) and one more round to
// write its text; calling again then, or after it wrote text, ends the
// run with the text so far, each call it dropped audited as limited.
func (r *looping) loop(ctx, runCtx context.Context) Ending {
	refused := false
	for {
		calls, said, end, stop := r.round(ctx, runCtx)
		switch {
		case stop:
			return end
		case len(calls) == 0:
			return Ending{}
		case r.Call.NoMoreTools && (said != "" || refused):
			for _, c := range calls {
				c = tools.Named(c)
				r.audit(runCtx, runs.HookCall{Tool: c.Name, Writes: r.Tools[c.Name].Writes}, "limited", nil)
			}
			return Ending{}
		case r.Call.NoMoreTools:
			refused = true
		}
		turn := runs.Turn{Text: said}
		if runs.RepeatsID(calls) {
			r.Call.Turns = append(r.Call.Turns, r.repeated(runCtx, turn, calls))
			continue
		}
		for _, c := range runs.Owned(calls) {
			r.inRound = turn
			u := r.use(runCtx, &c, false)
			turn.Calls = append(turn.Calls, c)
			if u.wait {
				turn.JudgeStreak = r.streak
				return Ending{wait: &pending{call: u.call, used: u, turns: append(slices.Clone(r.Call.Turns), turn)}}
			}
			turn.Results = append(turn.Results, u.result)
		}
		turn.JudgeStreak = r.streak
		r.Call.Turns = append(r.Call.Turns, turn)
		r.load(r.Call.Turns)
		r.Call.NoMoreTools = r.used >= r.Limits.MaxToolCalls
	}
}

// round streams one call of the model. It returns the tool calls it made
// and its text, or stop with how the run ended when it failed or a write
// was refused. A stopped call is read to its end, which reports what it
// used, or its estimate.
func (r *looping) round(ctx, runCtx context.Context) (calls []runs.ToolCall, said string, end Ending, stop bool) {
	var text strings.Builder
	var usage runs.Usage
	var refused error
	for d, err := range r.Writer.Stream(runCtx, r.Call) {
		if d.Usage != nil {
			usage = *d.Usage
		}
		switch {
		case refused != nil:
			continue
		case err != nil:
			r.Usage = r.Usage.Plus(usage)
			return nil, "", Ending{Failed: err}, true
		case d.Call != nil:
			calls = append(calls, *d.Call)
			continue
		case d.Text == "":
			continue
		}
		if text.Len() == 0 && r.Text.Len() > 0 {
			r.Text.WriteString("\n\n")
		}
		text.WriteString(d.Text)
		r.Text.WriteString(d.Text)
		refused = r.flush(ctx)
	}
	if refused != nil {
		r.Usage = r.Usage.Plus(usage.OrEstimate(r.Writer.Estimate(r.Call, text.String())))
		return nil, "", Ending{Refused: refused}, true
	}
	r.Usage = r.Usage.Plus(usage)
	return calls, text.String(), Ending{}, false
}

// flush stores the text so far once FlushEvery passed since the last
// time; a refused write stops the call.
func (r *looping) flush(ctx context.Context) error {
	if r.Now().Sub(r.flushed) < r.Limits.FlushEvery {
		return nil
	}
	r.flushed = r.Now()
	err := r.Store(ctx, r.Text.String())
	if err != nil {
		r.Cancel()
	}
	return err
}

// The results the model reads when a call did not run.
const (
	resultDenied     = "A rule of this workspace does not allow this call. Do not try it again; tell the person if it matters."
	resultRefused    = "The person refused this call; it did not run."
	resultUnknown    = "There is no such tool."
	resultUnloaded   = "This tool is not loaded. Load it with load_tools first; you can call it with call_tool from your next step on."
	resultUnfound    = "This tool is not loaded. Find it with find_tools first; you can call it by its name from your next step on."
	resultRepeated   = "Calls of one step must have different ids; none of this step's calls ran."
	resultTooMany    = "This answer has made as many tool calls as it may; answer with what you have."
	resultLoadersOut = "This answer has searched and loaded tools as often as it may; go on with the tools you have."
	resultNoAnswer   = "The call needs the person's confirmation, which cannot be asked for here."
)

// usedCall is how one call went: the call that ran (the tool a call_tool
// call names), the result the model reads, the request phase's verdict
// and the targets it matched; wait says a hook asks the person to
// confirm first, or with queued that a script waits for its sandbox.
type usedCall struct {
	call    runs.ToolCall
	result  runs.ToolResult
	verdict runs.Verdict
	targets []string
	wait    bool
	// queued is the sandbox run the call waits for, with wait.
	queued *sandbox.SandboxRun
	// asksRead says the confirmation it waits for also asks whether its
	// script may read the run's channel (a skill with metadata.api).
	asksRead bool
	// hc and trace are the call as the hooks saw it and how it was decided,
	// for the audit of a call that waits.
	hc    runs.HookCall
	trace trust.Trace
}

// run runs one call of the tool it names through the hooks (use): its
// input is parsed and what it names loaded first, so hooks match canonical
// targets; then the request phase, the tool, and the response phase on the
// result's texts before they are encoded. c's input becomes the canonical
// one, checked against its schema first (prepare). An observer's answer, which nobody asked for, never asks
// anybody to confirm, nor does a command.
func (r *looping) run(ctx context.Context, c *runs.ToolCall, confirmed bool) usedCall {
	t, known := r.Tools[c.Name]
	hc := runs.HookCall{
		Tool: c.Name, Writes: t.Writes, Asks: t.ConfirmByDefault, Confirmed: confirmed, Group: t.Group,
		ChannelID: r.Run.ChannelID, Unattended: !r.canAsk || r.asked.Unasked(),
	}
	var tr trust.Trace
	refuse := func(content, how string, v runs.Verdict) usedCall {
		r.trace(ctx, hc, how, v.Applied, tr)
		return usedCall{result: runs.ToolResult{CallID: c.ID, Content: content, IsError: true}, verdict: v, targets: hc.Targets}
	}
	p, content, how := r.prepared(ctx, c, t, known)
	if content != "" {
		return refuse(content, how, runs.Verdict{})
	}
	hc = r.described(hc, *c, t, p, &tr)
	verdict := r.requestFor(ctx, c, hc, t, &p, &tr)
	switch {
	case verdict.Outcome == runs.OutcomeDeny:
		return refuse(resultDenied, "denied", verdict)
	case verdict.Outcome == runs.OutcomeConfirm && (!r.canAsk || r.asked.Unasked()):
		return refuse(resultNoAnswer, "denied", verdict)
	case hc.Writes && r.asked.Unasked() && verdict.Trust == nil:
		// Nobody waits on the run: a write runs only as a trust rule
		// marked "also unattended" lifted it, never because no rule asks.
		return refuse(resultNoAnswer, "denied", verdict)
	case verdict.Outcome == runs.OutcomeConfirm:
		return usedCall{verdict: verdict, targets: hc.Targets, wait: true, asksRead: p.AsksRead, hc: hc, trace: tr}
	}
	// A call a rule lets run was counted against its caps as it was let
	// through (countered), whether it then fails, queues or runs.
	r.trusted(hc, &tr)
	r.show(ctx, trust.Receipt(c.Name, verdict.Trust, hc))
	out, err := t.Run(ctx, p)
	if queued := (*tools.ScriptQueued)(nil); errors.As(err, &queued) {
		return usedCall{verdict: verdict, targets: hc.Targets, wait: true, queued: &queued.Run, hc: hc, trace: tr}
	}
	if err != nil {
		return refuse(tools.ToolError(err), "failed", verdict)
	}
	for i, text := range out.Texts {
		out.Texts[i] = runs.Storable(text)
	}
	texts, applied := r.Chain.Response(hc, out.Texts)
	text, err := out.Encode(texts)
	if err != nil {
		return refuse(tools.ResultFailed, "failed", verdict)
	}
	r.trace(ctx, hc, "called", append(verdict.Applied, applied...), tr)
	r.called(c.Name, p.Skill.Name)
	if out.Usage != nil {
		r.Usage = r.Usage.Plus(*out.Usage)
	}
	result := runs.ToolResult{CallID: c.ID, Content: text, Read: out.Read, Images: out.Images, References: out.References, RunNote: out.RunNote}.Storable()
	return usedCall{result: result, verdict: verdict, targets: hc.Targets}
}

// prepared counts c and prepares its arguments (prepare): a tool the run
// does not offer or a failed preparation is the refusal's content and how
// it went instead.
func (r *looping) prepared(ctx context.Context, c *runs.ToolCall, t tools.Tool, known bool) (tools.ToolArgs, string, string) {
	if content, how := r.unrun(c.Name, t, known); content != "" {
		return tools.ToolArgs{}, content, how
	}
	r.count(c.Name)
	p, err := r.prepare(ctx, c, t)
	if err != nil {
		return tools.ToolArgs{}, tools.ToolError(err), "failed"
	}
	return p, "", ""
}

// called records a tool's call for the run's usage and the skill it
// used.
func (r *looping) called(tool, skill string) {
	r.Usage.Tools = runs.WithName(r.Usage.Tools, tool)
	if skill != "" {
		r.Usage.Skills = runs.WithName(r.Usage.Skills, skill)
	}
}

// unrun is why a call of name does not run, as the model reads it and the
// audit records it; "" when it may. It needs no input: no such tool, one
// not loaded, a writing one nobody asked for, or no calls left.
func (r *looping) unrun(name string, t tools.Tool, known bool) (content, how string) {
	switch {
	case !known:
		return resultUnknown, "unknown"
	case t.OnDemand() && !slices.Contains(r.loaded, name) && r.Call.ToolSearch:
		return resultUnfound, "unknown"
	case t.OnDemand() && !slices.Contains(r.loaded, name):
		return resultUnloaded, "unknown"
	case t.Writes && r.asked.Unasked() && !tools.Unattended(r.Chain, r.asked, name):
		return resultNoAnswer, "denied"
	case tools.Loads(name) && r.loaders >= tools.MaxLoaderCalls:
		return resultLoadersOut, "limited"
	case !tools.Loads(name) && r.used >= r.Limits.MaxToolCalls:
		return resultTooMany, "limited"
	}
	return "", ""
}

// repeated refuses every call of a round whose calls repeat an id: a
// result could not be tied to one call, so none runs (Turn.CallOf).
func (r *looping) repeated(ctx context.Context, turn runs.Turn, calls []runs.ToolCall) runs.Turn {
	for _, c := range calls {
		n := tools.Named(c)
		r.audit(ctx, runs.HookCall{Tool: n.Name, Writes: r.Tools[n.Name].Writes}, "denied", nil)
		turn.Calls = append(turn.Calls, c)
		turn.Results = append(turn.Results, runs.ToolResult{CallID: c.ID, Content: resultRepeated, IsError: true})
	}
	return turn
}
