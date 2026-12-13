// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the commands part's adapter on River: serve enqueues a slash
// command's run (CommandQueue), CommandWorker hands it to the
// commands.CommandWorker in the work role, and CommandSweeper closes the
// runs left writing.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// CommandQueue enqueues the slash commands' runs on the shared River client.
type CommandQueue struct{ *queue.Client }

// CommandKind is the River kind of a slash command's job: serve enqueues
// it once the run is recorded, the work role answers it.
const CommandKind = "assistant.command"

// commandArgs names the run only; what was asked stays in its answer in
// Redis, which expires, never in the jobs table.
type commandArgs struct {
	RunID uuid.UUID `json:"runId" river:"unique"`
}

// Kind implements river.JobArgs.
func (commandArgs) Kind() string { return CommandKind }

// InsertOpts implements river.JobArgsWithInsertOpts: the queue and the
// attempts of answers, whose slots commands share.
func (commandArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Name, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueCommand implements assistant.CommandQueue.
func (q *CommandQueue) EnqueueCommand(ctx context.Context, runID uuid.UUID) error {
	if err := q.Insert(ctx, commandArgs{RunID: runID}, nil); err != nil {
		return fmt.Errorf("insert command job: %w", err)
	}
	return nil
}

// Commands is what the worker needs of assistant.CommandWorker.
type Commands interface {
	Answer(ctx context.Context, runID uuid.UUID) error
	Abandon(ctx context.Context, runID uuid.UUID) error
	Timeout() time.Duration
}

// CommandWorker works command jobs as Worker works answers: a busy
// person's waits, the last failed attempt closes the run.
type CommandWorker struct {
	river.WorkerDefaults[commandArgs]
	commands Commands
	busyWait time.Duration
}

// NewCommandWorker returns the worker of command jobs.
func NewCommandWorker(commands Commands, busyWait time.Duration) *CommandWorker {
	return &CommandWorker{commands: commands, busyWait: busyWait}
}

// Work implements river.Worker.
func (w *CommandWorker) Work(ctx context.Context, job *river.Job[commandArgs]) error {
	err := w.commands.Answer(ctx, job.Args.RunID)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, runs.ErrBusy):
		return river.JobSnooze(w.busyWait)
	case job.Attempt >= job.MaxAttempts:
		return errors.Join(err, w.commands.Abandon(context.WithoutCancel(ctx), job.Args.RunID))
	default:
		return err
	}
}

// Timeout implements river.Worker.
func (w *CommandWorker) Timeout(*river.Job[commandArgs]) time.Duration { return w.commands.Timeout() }

// OpenRuns lists command runs still writing that started before a time.
type OpenRuns interface {
	OpenCommandRuns(ctx context.Context, before time.Time) ([]uuid.UUID, error)
}

// CommandSweeper closes as timed out the command runs still writing
// after their time whose job no longer runs or waits: one lost when the
// work role stopped past the last attempt, or never enqueued.
type CommandSweeper struct {
	Runs     OpenRuns
	Live     func(ctx context.Context, runIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	Commands interface {
		Abandon(ctx context.Context, runID uuid.UUID) error
	}
	After time.Duration
	Now   func() time.Time
}

// Sweep closes the stuck runs it finds and returns how many.
func (s CommandSweeper) Sweep(ctx context.Context) (int, error) {
	ids, err := s.Runs.OpenCommandRuns(ctx, s.Now().Add(-s.After))
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	live, err := s.Live(ctx, ids)
	if err != nil {
		return 0, err
	}
	closed := 0
	var errs []error
	for _, id := range ids {
		if live[id] {
			continue
		}
		if err := s.Commands.Abandon(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		closed++
	}
	return closed, errors.Join(errs...)
}

// LiveCommands reports which of the runs a job still works on or will.
func (q *CommandQueue) LiveCommands(ctx context.Context, runIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	return q.LiveOf(ctx, []string{CommandKind}, "runId", runIDs)
}
