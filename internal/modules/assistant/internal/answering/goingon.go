// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// keepProgress is how long progress may stay that its run's end did not
// drop. A job may wait long for its turn, and one that found its progress
// gone would run again what already ran.
const keepProgress = 7 * 24 * time.Hour

// keep keeps the run's progress with turns; began says the last call has
// no result and is about to run. A stop of the work role does not keep it
// from being written.
func (r *looping) keep(ctx context.Context, turns []runs.Turn, began bool) error {
	if r.Progress == nil {
		return nil
	}
	return r.Progress.KeepProgress(context.WithoutCancel(ctx), progress.Kept{
		RunID: r.Run.ID, RequestedBy: r.Run.RequestedBy, Confirmation: r.after, Turns: kept(turns), Began: began,
		Text: r.Text.String(), Usage: r.Run.Usage.Plus(r.Usage), Paid: paidBy(r.Run), At: r.Now(),
	})
}

// paidBy is what paid run's calls, without the key itself.
func paidBy(run runs.Run) runs.Charge {
	return runs.Charge{Payer: run.Payer, KeyID: run.KeyID, KeyScope: run.KeyScope, PersonID: run.RequestedBy, At: run.StartedAt}
}

// ran keeps the rounds so far once their calls ran. Without it a job that
// goes on would run the round's reading calls again, no worse: a call that
// writes ran only as its beginning was kept (begin).
func (r *looping) ran(ctx context.Context, turns []runs.Turn) {
	if err := r.keep(ctx, turns, false); err != nil {
		assistant.LogOr(r.Logger).LogAttrs(ctx, slog.LevelWarn, "keep a run's rounds",
			slog.String("run", r.Run.ID.String()), slog.Any("error", err))
	}
}

// begin keeps that the current call of tool t is about to run, if it
// writes. One whose beginning cannot be kept does not run: a job that runs
// again would not know of it.
func (r *looping) begin(ctx context.Context, writes bool) error {
	if !writes {
		return nil
	}
	err := r.keep(ctx, r.current, true)
	if err != nil {
		assistant.LogOr(r.Logger).LogAttrs(ctx, slog.LevelError, "keep that a call begins; it does not run",
			slog.String("run", r.Run.ID.String()), slog.Any("error", err))
	}
	return err
}

// goOn has the run start after turns: their calls count against its
// limit, and what they loaded stays loaded.
func (r *looping) goOn(turns []runs.Turn) {
	if len(turns) == 0 {
		return
	}
	r.streak = turns[len(turns)-1].JudgeStreak
	for _, t := range turns {
		for _, c := range t.Calls {
			r.count(c.Name)
		}
	}
}

// carried are the turns a run goes on with that was cut off: the rounds
// kept, a call that began and has no result told as one that may have run.
func (r *looping) carried(ctx context.Context, p progress.Kept) []runs.Turn {
	turns := slices.Clone(p.Turns)
	r.goOn(turns)
	if p.Unanswered() {
		last := &turns[len(turns)-1]
		last.Results = slices.Clone(last.Results)
		for _, c := range last.Calls[len(last.Results):] {
			r.audit(ctx, runs.HookCall{Tool: c.Name, Writes: r.Tools[c.Name].Writes}, "failed", nil)
			last.Results = append(last.Results, runs.ToolResult{CallID: c.ID, Content: resultInterrupted, IsError: true})
		}
	}
	r.load(turns)
	r.Call.NoMoreTools = r.used >= r.Limits.MaxToolCalls
	return turns
}

// progressOf is what is kept of the answer's run; false for nothing.
func (a *Answerer) progressOf(ctx context.Context, replyID uuid.UUID) (progress.Kept, bool, error) {
	if a.waits.Progress == nil {
		return progress.Kept{}, false, nil
	}
	p, err := a.waits.Progress.Progress(ctx, replyID)
	if errors.Is(err, assistant.ErrNotFound) {
		return progress.Kept{}, false, nil
	}
	return p, err == nil, err
}

// goingOn is how a job goes on with an answer no decision is taken for:
// after the rounds an attempt before kept, or from the start (nil).
func (a *Answerer) goingOn(ctx context.Context, replyID uuid.UUID) (*resumption, error) {
	p, found, err := a.progressOf(ctx, replyID)
	if err != nil || !found {
		return nil, err
	}
	return &resumption{progress: p}, nil
}

// forget ends the run of j's answer, which closed without it, and what is
// kept of it: no other job runs it.
func (a *Answerer) forget(ctx context.Context, j chat.AnswerJob) error {
	p, found, err := a.progressOf(ctx, j.ReplyID)
	if err != nil {
		return err
	}
	if !found {
		return a.turn.Runs.EndRun(ctx, closedRun(j, a.closedAs(ctx, j.ReplyID), a.now()))
	}
	return a.pay(ctx, j, p)
}

// forgetLeft is forget where another job's run may still go: that one
// records its end itself, or the sweep does once it is gone.
func (a *Answerer) forgetLeft(ctx context.Context, j chat.AnswerJob) error {
	p, found, err := a.progressOf(ctx, j.ReplyID)
	if err != nil || found && a.going(j, p) {
		return err
	}
	return a.forget(ctx, j)
}

// left is what is kept of j's answer by an attempt of j or by a run that
// can no longer be going (StaleAnswerAfter); zero for nothing.
func (a *Answerer) left(ctx context.Context, j chat.AnswerJob) (progress.Kept, error) {
	p, found, err := a.progressOf(ctx, j.ReplyID)
	if err != nil || !found || a.going(j, p) {
		return progress.Kept{}, err
	}
	return p, nil
}

// going reports whether the run that kept p may still go, in another job
// than j.
func (a *Answerer) going(j chat.AnswerJob, p progress.Kept) bool {
	return p.Confirmation != j.Confirmation && a.now().Sub(p.At) <= a.limits.StaleAnswerAfter
}

// pay records on the run of j's closed answer what the calls kept in p
// used and its row does not hold, ends the run if it is still writing, and
// drops p.
func (a *Answerer) pay(ctx context.Context, j chat.AnswerJob, p progress.Kept) error {
	j.RequestedBy = p.RequestedBy
	run, end := closedRun(j, a.closedAs(ctx, j.ReplyID), a.now()), a.turn.Runs.EndRun
	if p.Usage.Model != "" {
		end = func(ctx context.Context, run runs.Run) error { return a.record(ctx, run, p) }
	}
	if err := end(ctx, run); err != nil {
		return err
	}
	return a.waits.Progress.DropProgress(ctx, p.RunID, p.Confirmation)
}

// closedRun is the run of j's answer, which closed as answer without it.
func closedRun(j chat.AnswerJob, answer chat.Answer, at time.Time) runs.Run {
	return runs.Run{
		ID: j.ReplyID, AssistantID: j.AssistantID, ChannelID: j.ChannelID, MessageID: j.MessageID, RequestedBy: j.RequestedBy,
		State: answer.State, Problem: answer.Problem, FinishedAt: &at,
	}
}

// payKept records what an attempt before used of run, which goes on as
// resume says, if its row does not hold it yet: it is charged to what
// paid it, whoever pays from here on, and what run uses now is its own.
// It returns the decision run goes on after, if any.
func (a *Answerer) payKept(ctx context.Context, run runs.Run, resume *resumption) (uuid.UUID, error) {
	if resume == nil {
		return uuid.UUID{}, nil
	}
	after := resume.progress.Confirmation
	p, _, err := a.progressOf(ctx, run.ID)
	if err != nil || p.Usage.Model == "" {
		return after, err
	}
	return after, a.record(ctx, run, p)
}

// record stores run as it is with the usage kept in p, charged to the key
// that paid it, unless another recorded that already.
func (a *Answerer) record(ctx context.Context, run runs.Run, p progress.Kept) error {
	if p.Usage.Model != "" {
		paid := run
		paid.Usage, paid.Payer, paid.KeyID, paid.KeyScope = p.Usage, p.Paid.Payer, p.Paid.KeyID, p.Paid.KeyScope
		settled, err := a.waits.Progress.SettleProgress(ctx, paid, p.At)
		if err != nil {
			return err
		}
		if settled {
			a.spent(ctx, run.ID, p.Usage.CostUSD)
			a.spend.Billing.Settle(ctx, p.Paid, p.Usage.CostUSD)
			return nil
		}
	}
	return a.turn.Runs.FinishRun(ctx, run)
}

// over drops the progress an attempt kept that went on after confirmation
// after, once its end is recorded; a decision's job may have kept its own
// meanwhile. Left behind it goes with the next sweeps, so a failure is
// only logged.
func (a *Answerer) over(ctx context.Context, runID, after uuid.UUID) {
	if a.waits.Progress == nil {
		return
	}
	if err := a.waits.Progress.DropProgress(ctx, runID, after); err != nil {
		a.log.LogAttrs(ctx, slog.LevelWarn, "drop a run's rounds", slog.String("run", runID.String()), slog.Any("error", err))
	}
}

// sweepProgress ends what is kept of the closed answers whose run is gone,
// and drops the rounds of any after keepProgress.
func (a *Answerer) sweepProgress(ctx context.Context) error {
	if a.waits.Progress == nil {
		return nil
	}
	left, err := a.waits.Progress.LeftProgress(ctx, a.now().Add(-a.limits.StaleAnswerAfter))
	errs := []error{err}
	for _, j := range left {
		ctx := assistant.AsAssistant(ctx, j.AssistantID)
		reply, err := a.turn.Chat.Message(ctx, j.ReplyID)
		switch {
		case err != nil && !chat.Unreadable(err):
			errs = append(errs, err)
		case err != nil || !reply.Answer.Open() || reply.Deleted():
			errs = append(errs, a.forget(ctx, j))
		}
	}
	return errors.Join(append(errs, a.waits.Progress.PruneProgress(ctx, a.now().Add(-keepProgress)))...)
}
