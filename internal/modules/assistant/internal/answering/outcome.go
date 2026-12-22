// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// RunOutcome is how a run ended: the answer's text, its closing state and
// what it used. closed means the answer was closed meanwhile (deleted),
// so nothing more is written.
type RunOutcome struct {
	Text   string
	Answer chat.Answer
	Usage  runs.Usage
	closed bool
	// err is the infrastructure's error that ended the attempt: the answer
	// stays open and the job runs again.
	err error
	// charge is the key that paid, nil when no model was called.
	charge *runs.Charge
	// payer is the side billing settled, paid or refused; empty when
	// billing was not reached.
	payer    runs.Payer
	provider string
	// confirmation is the call the answer waits for, when it waits.
	confirmation *runs.Confirmation
	// compactionFailed says a summary could not be written; the answer
	// went on with the summary as it was.
	compactionFailed bool
	// version is the settings' version that answered, 0 before they were read.
	version int
}

// Failed is a run that ended failed with problem p.
func Failed(p chat.AnswerProblem) RunOutcome {
	return RunOutcome{Answer: assistant.FailedAnswer(p)}
}

// Done is a run that ended with text: failed when it is empty, cut off
// when the model stopped at its limit.
func Done(text string, usage runs.Usage) RunOutcome {
	out := RunOutcome{Text: text, Usage: usage, Answer: chat.Answer{State: chat.AnswerDone}}
	switch {
	case strings.TrimSpace(text) == "":
		out.Answer = Failed(chat.ProblemFailed).Answer
	case usage.CutOff:
		out.Answer.Problem = chat.ProblemCutOff
	}
	return out
}

// again is a run that err ended before it answered: the job runs it
// again, unless err is a refusal that would only repeat.
func again(err error) RunOutcome {
	out := Failed(chat.ProblemFailed)
	for _, refusal := range []error{
		reading.ErrNoTrigger, runs.ErrAskerGone, identity.ErrForbidden, assistant.ErrNotFound, chat.ErrNotFound, chat.ErrForbidden,
	} {
		if errors.Is(err, refusal) {
			return out
		}
	}
	out.err = err
	return out
}

// stopped is the outcome of a run whose write was refused: the answer was
// closed meanwhile, the assistant was disabled, or it may no longer write
// there. The text so far stays as it was last stored.
func (a *Answerer) stopped(ctx context.Context, j chat.AnswerJob, err error, usage runs.Usage) RunOutcome {
	if errors.Is(err, chat.ErrAnswerClosed) {
		return RunOutcome{closed: true, Usage: usage, Answer: a.closedAs(ctx, j.ReplyID)}
	}
	problem := chat.ProblemNoAccess
	if account, lookup := a.turn.Accounts.AssistantAccount(ctx, j.AssistantID); lookup == nil && account.Disabled {
		problem = chat.ProblemDisabled
	}
	return RunOutcome{Usage: usage, Answer: Failed(problem).Answer}
}

// finish records the run, closes its answer or makes it wait, and audits
// it. The run comes first: its cost is never lost with a crash, and the
// decision's job, which may start the moment the answer waits, finds no
// usage that no run holds. A job that runs again after a crash or a
// failure in between makes its last call again, and adds that one. An
// answer the assistant may no longer write text into is closed with
// noAccess. after is the decision the run went on after, if any.
func (a *Answerer) finish(ctx context.Context, run runs.Run, out RunOutcome, after uuid.UUID) error {
	recorded := a.ended(run, out, nil)
	if err := a.settle(ctx, recorded, out); err != nil {
		return err
	}
	closeErr := a.close(ctx, run.ID, &out)
	run = a.ended(run, out, closeErr)
	if out.confirmation != nil && run.State != chat.AnswerWaiting {
		// The answer did not begin to wait: nothing waits for the decision.
		_, _ = a.waits.Confirmations.Expire(ctx, out.confirmation.ID, a.now())
	}
	if run.State != recorded.State || run.Problem != recorded.Problem {
		stored := run // which holds the usage already
		stored.Usage, stored.Payer = runs.Usage{CutOff: run.Usage.CutOff}, ""
		if err := a.turn.Runs.FinishRun(ctx, stored); err != nil {
			return errors.Join(closeErr, err)
		}
	}
	if closeErr != nil {
		return closeErr
	}
	// Its rounds are over, or wait with its confirmation.
	a.over(ctx, run.ID, after)
	// A waiting answer is recorded once it closes; its call is the tool
	// call's entry.
	if run.State != chat.AnswerWaiting {
		a.turn.Audit.Record(ctx, answeredEntry(run))
	}
	return nil
}

// ended is run as out ended it; failed when closing its answer failed.
func (a *Answerer) ended(run runs.Run, out RunOutcome, closeErr error) runs.Run {
	end := a.now()
	run.State, run.Problem, run.Usage, run.FinishedAt = out.Answer.State, out.Answer.Problem, out.Usage, &end
	run.Provider = out.provider
	run.CompactionFailed = out.compactionFailed
	run.AssistantVersion = out.version
	if out.charge != nil {
		run.KeyID, run.KeyScope = out.charge.KeyID, out.charge.KeyScope
	}
	if out.closed || closeErr != nil {
		run.State = chat.AnswerFailed
	}
	run.Payer = cmp.Or(out.payer, run.Payer)
	return run
}

// settle records what run used, once for each attempt, and charges it to
// the key that paid: a job that runs again adds its own calls.
func (a *Answerer) settle(ctx context.Context, run runs.Run, out RunOutcome) error {
	// Without a side from billing the run keeps the one stored, which an
	// attempt before may have settled.
	run.Payer = out.payer
	if err := a.turn.Runs.FinishRun(ctx, run); err != nil {
		return err
	}
	a.spent(ctx, run.ID, out.Usage.CostUSD)
	if out.charge != nil {
		a.spend.Billing.Settle(ctx, *out.charge, out.Usage.CostUSD)
	}
	return nil
}

// close writes the outcome's text and state, unless the answer was closed
// meanwhile.
func (a *Answerer) close(ctx context.Context, replyID uuid.UUID, out *RunOutcome) error {
	if out.closed {
		return nil
	}
	err := a.turn.Chat.WriteAnswer(ctx, replyID, out.Text, out.Answer)
	if errors.Is(err, chat.ErrAnswerHeld) {
		err = a.heldText(ctx, replyID, out)
	}
	if chat.Unreadable(err) || errors.Is(err, chat.ErrConflict) || errors.Is(err, chat.ErrEncrypted) {
		out.Answer = Failed(chat.ProblemNoAccess).Answer
		err = a.closeQuietly(ctx, replyID, out.Answer)
	}
	if errors.Is(err, chat.ErrAnswerClosed) {
		// Someone stopped it meanwhile: the run records how.
		out.closed, out.Answer = true, a.closedAs(ctx, replyID)
		return nil
	}
	return err
}

// end closes j's answer with problem p before its run went on.
func (a *Answerer) end(ctx context.Context, j chat.AnswerJob, p chat.AnswerProblem) error {
	if err := a.closeQuietly(ctx, j.ReplyID, Failed(p).Answer); err != nil {
		return err
	}
	return a.forget(ctx, j)
}

func (a *Answerer) closeQuietly(ctx context.Context, replyID uuid.UUID, answer chat.Answer) error {
	err := a.turn.Chat.WriteAnswer(ctx, replyID, "", answer)
	if errors.Is(err, chat.ErrAnswerClosed) {
		return nil
	}
	return err
}

// closedAs is how an answer that was closed meanwhile ended, as the run
// records it: canceled or taken over when someone stopped it, failed
// otherwise.
func (a *Answerer) closedAs(ctx context.Context, replyID uuid.UUID) chat.Answer {
	m, err := a.turn.Chat.Message(ctx, replyID)
	if err != nil || m.Answer.Open() || m.Answer.Problem == "" {
		return Failed(chat.ProblemFailed).Answer
	}
	return chat.Answer{State: chat.AnswerFailed, Problem: m.Answer.Problem}
}

// Abandon closes the answer of a job that will not run again, so its
// thread shows that it failed, and its run with it.
func (a *Answerer) Abandon(ctx context.Context, j chat.AnswerJob) error {
	ctx = assistant.AsAssistant(ctx, j.AssistantID)
	answer := Failed(chat.ProblemFailed).Answer
	err := a.turn.Chat.WriteAnswer(ctx, j.ReplyID, "", answer)
	switch {
	case errors.Is(err, chat.ErrAnswerClosed), errors.Is(err, chat.ErrNotFound):
		return a.forget(ctx, j)
	case err != nil:
		return err
	}
	p, _, err := a.progressOf(ctx, j.ReplyID)
	if err != nil {
		return err
	}
	if err := a.record(ctx, closedRun(j, answer, a.now()), p); err != nil {
		return err
	}
	return a.forget(ctx, j)
}

// interrupted keeps the answer of a run open that a stop of the work role
// canceled (internal/app/work.go) or the infrastructure's error ended, as
// a crash would, so its job goes on after what the run kept; the calls
// made so far are recorded and paid, as every attempt's are.
func (a *Answerer) interrupted(ctx context.Context, run runs.Run, out RunOutcome, why error) error {
	state, problem := run.State, run.Problem
	run = a.ended(run, out, nil)
	if out.err == nil {
		run.State, run.Problem = state, problem
	}
	return errors.Join(why, a.settle(ctx, run, out))
}

// spent adds the call's cost to the invocation of the reply: the log
// shows what the run cost (ADR 0040). The run and its bill hold the cost
// already, so a failure here is logged and costs the answer nothing.
func (a *Answerer) spent(ctx context.Context, replyID uuid.UUID, cost float64) {
	if a.spend.Spent == nil {
		return
	}
	if err := a.spend.Spent(ctx, replyID, cost); err != nil {
		a.log.LogAttrs(ctx, slog.LevelWarn, "log the run's cost on its invocation", slog.Any("error", err))
	}
}
