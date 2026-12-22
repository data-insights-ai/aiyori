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
		Text: r.Text.String(), Usage: r.Run.Usage.Plus(r.Usage), At: r.Now(),
	})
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

// forget drops the progress of j's answer, which closed without its run
// going on, and records on the run what its calls had used.
func (a *Answerer) forget(ctx context.Context, j chat.AnswerJob) error {
	p, found, err := a.progressOf(ctx, j.ReplyID)
	if err != nil || !found {
		return err
	}
	if p.Usage.Model != "" {
		answer, end := a.closedAs(ctx, j.ReplyID), a.now()
		run := runs.Run{
			ID: j.ReplyID, AssistantID: j.AssistantID, ChannelID: j.ChannelID, MessageID: j.MessageID, RequestedBy: p.RequestedBy,
			State: answer.State, Problem: answer.Problem, Usage: p.Usage, FinishedAt: &end,
		}
		if err := a.turn.Runs.FinishRun(ctx, run); err != nil {
			return err
		}
	}
	return a.waits.Progress.DropProgress(ctx, j.ReplyID)
}

// over drops the progress of a run whose end is recorded. Left behind it
// goes with the next sweeps (keepProgress), so a failure is only logged.
func (a *Answerer) over(ctx context.Context, runID uuid.UUID) {
	if a.waits.Progress == nil {
		return
	}
	if err := a.waits.Progress.DropProgress(ctx, runID); err != nil {
		a.log.LogAttrs(ctx, slog.LevelWarn, "drop a run's rounds", slog.String("run", runID.String()), slog.Any("error", err))
	}
}
