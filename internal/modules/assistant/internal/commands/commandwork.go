// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// CommandWorker answers the slash commands serve started, in the work
// role, which alone calls the providers (docs/adr/0013-egress.md): a job
// names the run, the request is in its answer. It reads as the caller,
// streams the text into the answer every FlushEvery, tells the caller's
// browsers of each change, and closes the answer and the run.
type CommandWorker struct {
	commandBase
	runs      CommandRuns
	billing   runs.Billing
	callers   runs.Callers
	writer    runs.Writer
	skills    runs.Skills
	proposals runs.SkillProposals
	conns     runs.Connectors
	modules   tools.ModuleTools
	memory    tools.Memory
	search    runs.Searcher
	asks      searching.Questions
	handbook  searching.Handbook
	hooks     runs.Hooks
	audit     assistant.Audit
	answers   assistant.CommandAnswers
	live      Live
	slots     *admission.Slots
	log       *slog.Logger
}

// CommandWorkerPorts are the ports a CommandWorker works on.
type CommandWorkerPorts struct {
	Store    assistant.Store
	Runs     CommandRuns
	Accounts assistant.Accounts
	Models   assistant.Models
	Billing  runs.Billing
	// Callers tells whether the caller may still read, and as whom.
	Callers runs.Callers
	Writer  runs.Writer
	Chat    Reader
	People  runs.Directory
	Answers assistant.CommandAnswers
	Live    Live
	// Skills are the approved skills a command may read; nil offers none.
	Skills runs.Skills
	// SkillProposals keeps what a command proposes of skills; nil offers
	// no proposing.
	SkillProposals runs.SkillProposals
	// ModuleTools are the other modules' tools a revision's context offers
	// (a calendar's), reached in the api; nil offers none.
	ModuleTools tools.ModuleTools
	// Connectors are the remote MCP servers a command may call with the
	// person's own connection; nil offers none.
	Connectors runs.Connectors
	// Memory is the channels' record and the owners' notes, and proposes
	// the entries of /decisions; nil none of that.
	Memory tools.Memory
	// Search is the workspace search /ask may use (search_workspace) as
	// the caller, Questions embeds its questions; nil Search offers none,
	// nil Questions searches by words alone.
	Search    runs.Searcher
	Questions searching.Questions
	// Handbook answers /ask's questions about Aiyori (search_handbook);
	// nil offers none.
	Handbook searching.Handbook
	// Hooks are the rules a command's tool calls pass, the person's; nil
	// runs none.
	Hooks runs.Hooks
	// Audit records each answer and each skill it reads; nil records nothing.
	Audit assistant.Audit
	// Slots bound the calls at once, shared with the answers to mentions;
	// nil gives the commands slots of their own (tests).
	Slots *admission.Slots
	// Log takes what fails after the model was called; nil discards it.
	Log *slog.Logger
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// NewCommandWorker returns the worker on its ports within limits.
func NewCommandWorker(p CommandWorkerPorts, limits runs.Limits) *CommandWorker {
	w := &CommandWorker{
		commandBase: newCommandBase(p.Store, p.Accounts, p.Models, p.Chat, p.People, limits, p.Now),
		runs:        p.Runs, billing: p.Billing, callers: p.Callers, writer: p.Writer, skills: p.Skills,
		proposals: p.SkillProposals, conns: p.Connectors, modules: p.ModuleTools, memory: p.Memory, search: p.Search,
		asks: p.Questions, handbook: p.Handbook, hooks: p.Hooks, audit: p.Audit, answers: p.Answers, live: p.Live,
		slots: admission.SlotsOr(p.Slots, limits), log: assistant.LogOr(p.Log),
	}
	if w.audit == nil {
		w.audit = assistant.NoAudit{}
	}
	if w.hooks == nil {
		w.hooks = runs.NoHooks{}
	}
	return w
}

// Timeout is how long a job may take: the call and the writes around it.
func (w *CommandWorker) Timeout() time.Duration { return w.limits.RunTimeout + time.Minute }

// Answer answers the run's command once: a run that is closed is left
// alone, so a retried job does not answer twice. ErrBusy when the
// caller has too many calls going; another error is the infrastructure's,
// and the job tries again.
func (w *CommandWorker) Answer(ctx context.Context, runID uuid.UUID) error {
	r, answer, open, err := w.open(ctx, runID)
	if err != nil || !open {
		return err
	}
	release, ok, err := w.slots.TryAcquire(ctx, r.RequestedBy)
	if err != nil {
		return err
	}
	if !ok {
		return runs.ErrBusy
	}
	defer release()
	p, problem, err := w.prepareRun(ctx, r, answer.Request)
	if err != nil {
		return err
	}
	// A job that runs again after this reads no draft, and fails (open).
	w.forgetDraft(ctx, &answer)
	if problem != "" {
		w.close(ctx, r, answer, answering.RunOutcome{Answer: answering.Failed(chat.AnswerProblem(problem)).Answer}, runs.Charge{})
		return nil
	}
	w.stream(ctx, r, p, answer)
	return nil
}

// open is the run and its answer while the run is open. One whose answer
// is gone (dismissed before the call, or expired), or a revision whose
// draft was read already, closes as failed without a call.
func (w *CommandWorker) open(ctx context.Context, runID uuid.UUID) (runs.Run, assistant.CommandAnswer, bool, error) {
	r, err := w.runs.CommandRun(ctx, runID)
	if errors.Is(err, assistant.ErrNotFound) || (err == nil && r.State != chat.AnswerWriting) {
		return runs.Run{}, assistant.CommandAnswer{}, false, nil
	}
	if err != nil {
		return runs.Run{}, assistant.CommandAnswer{}, false, err
	}
	answer, err := w.answers.Answer(ctx, runID)
	if errors.Is(err, assistant.ErrNotFound) {
		w.close(ctx, r, assistant.CommandAnswer{}, answering.RunOutcome{Answer: answering.Failed(chat.ProblemFailed).Answer}, runs.Charge{})
		return runs.Run{}, assistant.CommandAnswer{}, false, nil
	}
	if err == nil && answer.Request.Name == assistant.DraftCommand && answer.Request.Draft.Read {
		// A job that runs again after its draft was read and forgotten.
		w.close(ctx, r, answer, answering.RunOutcome{Answer: answering.Failed(chat.ProblemFailed).Answer}, runs.Charge{})
		return runs.Run{}, assistant.CommandAnswer{}, false, nil
	}
	return r, answer, err == nil, err
}

// prepareRun builds the call as the caller would have it now: as they
// are now, with the key they ran it with (noAccess once disabled, the key
// revoked, or one that does not read the channel), their view of the channel, the scope
// of the request as it was asked, and the key that pays with its secret.
// A problem is why there is no call.
func (w *CommandWorker) prepareRun(ctx context.Context, r runs.Run, req assistant.CommandRequest) (prepared, string, error) {
	principal, err := w.callers.PrincipalOf(ctx, r.RequestedBy, req.KeyID)
	if err == nil {
		principal, err = principal.Doing(identity.ScopeChatRead)
	}
	switch {
	case errors.Is(err, identity.ErrNotFound), errors.Is(err, identity.ErrUnauthenticated), errors.Is(err, identity.ErrForbidden):
		return prepared{}, string(chat.ProblemNoAccess), nil
	case err != nil:
		return prepared{}, "", err
	}
	caller := identity.WithPrincipal(ctx, principal)
	view, err := w.chat.Channel(caller, r.ChannelID)
	switch {
	case chat.Unreadable(err):
		return prepared{}, string(chat.ProblemNoAccess), nil
	case err != nil:
		return prepared{}, "", err
	}
	people, err := w.people.Directory(caller)
	if err != nil {
		return prepared{}, "", fmt.Errorf("directory: %w", err)
	}
	sc, err := requestScope(req, view, zoneOf(people, r.RequestedBy))
	if err != nil {
		return prepared{}, string(chat.ProblemFailed), nil
	}
	sc.caller = r.RequestedBy
	who, err := w.accounts.AssistantAccount(caller, r.AssistantID)
	if err != nil {
		return prepared{}, string(chat.ProblemFailed), nil
	}
	if req.Name != assistant.TranslateCommand && req.Name != assistant.DraftCommand && principal.Allows(identity.ScopeMemoryRead) {
		sc.remember = w.remembered(caller, who, r, req.Name != "decisions")
	}
	p, problem := w.prepare(caller, who, sc, people, w.billing.Charge)
	if problem != "" {
		return p, problem, nil
	}
	// A command is the person's own use: their skills, rules and
	// connections, never a channel's.
	scope := runs.RunScope{AssistantID: r.AssistantID, PersonID: r.RequestedBy, Limited: p.limit.Limited, Connectors: p.limit.Connectors}
	if p.chain, err = w.hooks.Chain(ctx, scope); err != nil {
		return prepared{}, "", err
	}
	p.caller = principal
	p.asking = req.Arguments
	problem, err = w.equip(ctx, &p, r, req, principal, scope)
	return p, problem, err
}

// errDismissed stops a command's call: its caller dismissed the answer,
// or it expired, so nobody reads its text.
var errDismissed = errors.New("assistant: the command's answer is gone")

// stream runs the command's rounds within RunTimeout, the same as an
// answer's, and stores the text so far every FlushEvery, each time
// telling the caller's browsers, then closes the answer and the run. A
// failed call keeps the text it wrote; one whose answer its caller
// dismissed stops, and its run closes as failed with what it used. A
// rule that asks for a confirmation refuses the call: a command has no
// answer that could wait.
func (w *CommandWorker) stream(ctx context.Context, r runs.Run, p prepared, answer assistant.CommandAnswer) {
	runCtx, cancel := context.WithTimeout(ctx, w.limits.RunTimeout)
	defer cancel()
	rs := &answering.Rounds{
		Writer: w.writer, Limits: w.limits, Now: w.now, Log: w.audit, Logger: w.log, Chain: p.chain, Tools: p.tools,
		Run: r, Target: "channels/" + r.ChannelID.String(),
		Store: func(ctx context.Context, text string) error {
			answer.Markdown = shown(p, text)
			if w.publish(ctx, answer) {
				return errDismissed
			}
			return nil
		},
		Cancel: cancel,
		// A command reads a conversation of others: a call that sends out
		// asks, and so is refused, unless it sends only the caller's words.
		Asking: p.asking, Foreign: []string{"conversation"}, Read: p.read,
	}
	st := rs.Start(p.call)
	r.AssistantVersion = p.version
	end := rs.Loop(ctx, runCtx, st)
	text, err := searching.Cited(identity.WithPrincipal(ctx, p.caller), w.search, uuid.UUID{}, st.Text.String())
	if err != nil {
		// Written and paid for, as an answer is.
		w.log.LogAttrs(ctx, slog.LevelWarn, "a command's answer without its links", slog.String("run", r.ID.String()), slog.Any("error", err))
	}
	text = shown(p, text)
	out := answering.Done(text, st.Usage)
	switch {
	case end.Refused != nil:
		out = answering.RunOutcome{Text: text, Usage: st.Usage, Answer: answering.Failed(chat.ProblemFailed).Answer}
	case end.Failed != nil:
		out = answering.RunOutcome{Text: text, Usage: st.Usage, Answer: answering.Failed(assistant.ProblemOf(runCtx, end.Failed)).Answer}
	}
	w.close(context.WithoutCancel(ctx), r, answer, markLeftOut(out, p), p.charge)
}

// Abandon closes the run of a job that will not run again, and its
// answer if it is kept, as timed out with the text it has, and settles
// what the run recorded.
func (w *CommandWorker) Abandon(ctx context.Context, runID uuid.UUID) error {
	r, err := w.runs.CommandRun(ctx, runID)
	if errors.Is(err, assistant.ErrNotFound) || (err == nil && r.State != chat.AnswerWriting) {
		return nil
	}
	if err != nil {
		return err
	}
	answer, err := w.answers.Answer(ctx, runID)
	if err != nil && !errors.Is(err, assistant.ErrNotFound) {
		return err
	}
	paid := runs.Charge{Payer: r.Payer, KeyID: r.KeyID, KeyScope: r.KeyScope, PersonID: r.RequestedBy, At: r.StartedAt}
	used := r.Usage.CostUSD
	r.Usage = runs.Usage{} // on the run already; FinishRun adds
	w.close(ctx, r, answer, answering.RunOutcome{Text: answer.Markdown, Answer: answering.Failed(chat.ProblemTimedOut).Answer}, paid)
	if used > 0 {
		w.billing.Settle(ctx, paid, used)
	}
	return nil
}

// close writes the answer's end, when it is kept, and the run's, settles
// what the call used on the key that paid, and audits it.
func (w *CommandWorker) close(ctx context.Context, r runs.Run, answer assistant.CommandAnswer, out answering.RunOutcome, paid runs.Charge) {
	if answer.ID != (uuid.UUID{}) {
		answer.Markdown, answer.State, answer.Problem = out.Text, out.Answer.State, out.Answer.Problem
		w.publish(ctx, answer)
	}
	end := w.now()
	r.State, r.Problem, r.Usage, r.FinishedAt = out.Answer.State, out.Answer.Problem, out.Usage, &end
	r.KeyID, r.KeyScope = paid.KeyID, paid.KeyScope
	if err := w.runs.FinishRun(ctx, r); err != nil {
		w.log.LogAttrs(ctx, slog.LevelError, "finish a command's run", slog.String("run", r.ID.String()), slog.Any("error", err))
	}
	if out.Usage.CostUSD > 0 {
		w.billing.Settle(ctx, paid, out.Usage.CostUSD)
	}
	w.audit.Record(ctx, commandEntry(r, answer.Request.Name))
}

// publish stores the answer so far, if its caller has not dismissed it,
// and tells their browsers; gone is true when it was dismissed or
// expired. A write that fails leaves the caller with the text before it;
// the run still records the call.
func (w *CommandWorker) publish(ctx context.Context, a assistant.CommandAnswer) (gone bool) {
	kept, err := w.answers.UpdateAnswer(ctx, a)
	if err != nil {
		w.log.LogAttrs(ctx, slog.LevelError, "store a command's answer", slog.String("answer", a.ID.String()), slog.Any("error", err))
		return false
	}
	if !kept {
		return true
	}
	if err := w.live.CommandAnswerUpdated(ctx, a.OwnerID, a.ID); err != nil {
		w.log.LogAttrs(ctx, slog.LevelWarn, "tell about a command's answer", slog.String("answer", a.ID.String()), slog.Any("error", err))
	}
	return false
}

// commandEntry records a command's answer by its identifiers and how it
// ended, never its text: the assistant acted, for the person who ran it.
func commandEntry(r runs.Run, name string) audit.Entry {
	outcome := audit.OutcomeSuccess
	if r.State != chat.AnswerDone {
		outcome = audit.OutcomeFailure
	}
	return audit.Entry{
		Action: audit.AssistantAnswered, Target: "channels/" + r.ChannelID.String(), Actor: r.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": r.RequestedBy.String(), "channel": r.ChannelID.String(), "trigger": string(r.Trigger), "payer": string(r.Payer), "command": name,
			audit.Run: r.ID.String(), "state": string(r.State), "problem": string(r.Problem),
		},
	}
}

// shown is a command's text as its caller reads it: each ref the model
// wrote a member's mention, which shows their name (runs.Roster.Mentions).
// The answer is no message, so it notifies nobody.
func shown(p prepared, text string) string {
	if p.show != nil {
		return p.show(text)
	}
	return p.people.Mentions(text, true)
}
