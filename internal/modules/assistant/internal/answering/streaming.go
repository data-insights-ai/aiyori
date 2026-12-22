// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// others is what of a run's context others wrote, read before
// compaction: names for the taint (Material.Foreign), the material for
// the record (Material.Read).
type others struct {
	names []string
	read  []memory.Material
}

// stream runs an answer's rounds within the run's time and stores the
// text so far every FlushEvery, so readers see it grow. Each write checks
// again that the assistant is enabled and may write there, the first
// before the model is called, so losing either stops the run at the next
// flush. A resumed run starts with the rounds its confirmation kept and
// the decided call's result. A woken run (a follow-up, a task) runs with
// nobody there to ask: a call that needs a confirmation is refused. Every
// text it stores mentions as say lets it (runs.Roster.Mentions). foreign
// taints its calls (Rounds.Foreign) and its material goes to
// propose_entries (Rounds.Read); instructed, a woken run's task, counts as
// the person's words.
func (a *Answerer) stream(
	ctx context.Context, j chat.AnswerJob, run runs.Run, call runs.Call, chain runs.Chain,
	tools map[string]tools.Tool, resume *resumption, say func(string) string, foreign others, instructed string,
) RunOutcome {
	// Stopping the answer (StopAnswer) cancels the model call at once.
	watched, unwatch := a.waits.Stops.Watch(ctx, j.ReplyID)
	defer unwatch()
	runCtx, cancel := context.WithTimeout(watched, a.limits.RunTimeout)
	defer cancel()
	if err := a.turn.Chat.WriteAnswer(ctx, j.ReplyID, "", chat.Answer{State: chat.AnswerWriting}); err != nil {
		return a.stopped(ctx, j, err, runs.Usage{})
	}
	rounds := &Rounds{
		Writer: a.turn.Writer, Limits: a.limits, Now: a.now, Log: a.turn.Audit, Logger: a.log, Chain: chain, Tools: tools,
		Run: run, Target: "messages/" + j.ReplyID.String(), asked: j.Asked, canAsk: a.waits.Confirmations != nil && j.Wake == nil,
		Store: func(ctx context.Context, text string) error {
			// An answer held for its person streams no text; it ends as a
			// preview (heldText).
			if err := a.turn.Chat.WriteAnswer(ctx, j.ReplyID, say(text), chat.Answer{State: chat.AnswerWriting}); !errors.Is(err, chat.ErrAnswerHeld) {
				return err
			}
			return nil
		},
		step:   func(ctx context.Context, s chat.AnswerStep) { _ = a.turn.Chat.StepAnswer(ctx, j.ReplyID, s) },
		Cancel: cancel, Uses: a.tools.uses(run.ID), Asking: strings.TrimSpace(a.tools.kit.AskingText(ctx, j) + "\n" + instructed),
		Foreign: foreign.names, Read: foreign.read,
	}
	r := &looping{Rounds: rounds, RunState: rounds.Start(call)}
	if resume != nil {
		r.Text.WriteString(resume.text)
		turns, wait := r.resumed(runCtx, resume.confirmation)
		r.Call.Turns = turns
		if wait != nil {
			return a.hold(ctx, r, j, wait)
		}
	}
	end := r.loop(ctx, runCtx)
	switch {
	case end.Failed != nil:
		return RunOutcome{Text: r.Text.String(), Answer: Failed(assistant.ProblemOf(runCtx, end.Failed)).Answer, Usage: r.Usage}
	case end.Refused != nil:
		return a.stopped(ctx, j, end.Refused, r.Usage)
	case end.wait != nil:
		return a.hold(ctx, r, j, end.wait)
	}
	return Done(withSources(r.Text.String(), readIn(r.Call.Turns)), r.Usage)
}

// keptResults is how many characters of earlier results a confirmation
// keeps; past them a result says it was left out, so the stored rounds
// stay small while the model still knows what ran.
const keptResults = 200_000

// leftOut is what the model reads of a result a confirmation did not keep.
const leftOut = "(This result was not kept while the answer waited; call the tool again if you need it.)"

// kept are turns as a confirmation stores them.
func kept(turns []runs.Turn) []runs.Turn {
	out := make([]runs.Turn, len(turns))
	budget := keptResults
	for i := len(turns) - 1; i >= 0; i-- {
		out[i] = turns[i]
		out[i].Results = slices.Clone(turns[i].Results)
		for k, res := range out[i].Results {
			budget -= len(res.Content)
			if budget < 0 {
				out[i].Results[k].Content = leftOut
			}
		}
	}
	return out
}

// hold ends this part of the run on a call that waits: for its
// sandbox, or for the person to confirm it.
func (a *Answerer) hold(ctx context.Context, r *looping, j chat.AnswerJob, p *pending) RunOutcome {
	if p.used.queued != nil {
		return a.queueFor(ctx, r, j, p)
	}
	return a.waitFor(ctx, r, j, p)
}

// waitFor asks the person to confirm p's call and ends this part of the
// run: the answer waits until they decide or the time is up.
func (a *Answerer) waitFor(ctx context.Context, r *looping, j chat.AnswerJob, p *pending) RunOutcome {
	now := a.now()
	conf := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, Job: j, Call: p.call, Turns: kept(p.turns),
		Target: p.used.targets[0], HookID: p.used.verdict.Hook, Ask: p.used.verdict.Ask,
		State: runs.ConfirmationPending, CreatedAt: now, ExpiresAt: now.Add(a.limits.ConfirmFor), ReadsChannel: p.used.asksRead,
	}
	conf.Job.Confirmation = uuid.UUID{}
	hc := p.used.hc
	if err := a.waits.Confirmations.Ask(ctx, conf); err != nil {
		r.trace(ctx, hc, "failed", p.used.verdict.Applied, p.used.trace)
		return RunOutcome{Text: r.Text.String(), Usage: r.Usage, Answer: Failed(chat.ProblemFailed).Answer}
	}
	r.trace(ctx, hc, "confirmation", p.used.verdict.Applied, p.used.trace)
	waiting := chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingConfirmation}
	return RunOutcome{Text: r.Text.String(), Usage: r.Usage, Answer: waiting, confirmation: &conf}
}

// queueFor queues the run p waits for, with a confirmation of kind
// sandbox that its run decides once it ended, and ends this part of the
// run: the answer waits, showing its place in the queue, for at most
// MaxWait.
func (a *Answerer) queueFor(ctx context.Context, r *looping, j chat.AnswerJob, p *pending) RunOutcome {
	now := a.now()
	conf := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox, Job: j, Call: p.call, Turns: kept(p.turns), Target: p.used.targets[0],
		State: runs.ConfirmationPending, CreatedAt: now, ExpiresAt: now.Add(a.waits.Sandbox.MaxWait),
		Ask: runs.Ask{DecidedBy: p.used.trace.DecidedBy},
	}
	conf.Job.Confirmation = uuid.UUID{}
	run := *p.used.queued
	run.ID, run.ConfirmationID, run.QueuedAt = uuid.NewV7(), conf.ID, now
	hc := p.used.hc
	placings, err := a.waits.SandboxRuns.Queue(ctx, conf, run, a.waits.Sandbox, now)
	if err != nil {
		r.trace(ctx, hc, "failed", p.used.verdict.Applied, p.used.trace)
		return RunOutcome{Text: r.Text.String(), Usage: r.Usage, Answer: Failed(chat.ProblemFailed).Answer}
	}
	r.trace(ctx, hc, "queued", p.used.verdict.Applied, p.used.trace)
	place := 0
	for _, pl := range placings {
		if pl.RunID == run.ID {
			place = pl.Place
		}
	}
	sandbox.PlaceAnswers(ctx, a.turn.Chat, slices.DeleteFunc(placings, func(pl sandbox.Placing) bool { return pl.RunID == run.ID }))
	answer := chat.Answer{State: chat.AnswerWaiting, WaitingFor: chat.WaitingSandbox, Place: place}
	return RunOutcome{Text: r.Text.String(), Usage: r.Usage, Answer: answer, confirmation: &conf}
}
