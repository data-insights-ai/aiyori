// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the upkeep part's adapter on River: the api enqueues an
// upkeep run (Queue), Worker hands it to the upkeep.Keeper in the work
// role.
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
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep"
)

// UpkeepQueue enqueues the upkeep runs on the shared River client.
type UpkeepQueue struct{ *queue.Client }

type args struct {
	RunID      uuid.UUID `json:"runId" river:"unique"`
	DocumentID uuid.UUID `json:"documentId,omitzero"`
	Since      time.Time `json:"since,omitzero"`
}

// Kind implements river.JobArgs.
func (args) Kind() string { return "assistant.upkeep" }

// InsertOpts implements river.JobArgsWithInsertOpts: one attempt, on the
// answers' queue, whose slots upkeep shares.
func (args) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Name, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueUpkeep implements upkeep.Queue.
func (q *UpkeepQueue) EnqueueUpkeep(ctx context.Context, j upkeep.Job) error {
	if err := q.Insert(ctx, args(j), nil); err != nil {
		return fmt.Errorf("insert upkeep job: %w", err)
	}
	return nil
}

// Keeper is what the worker needs of upkeep.Keeper.
type Keeper interface {
	Keep(ctx context.Context, j upkeep.Job) error
	Abandon(ctx context.Context, runID uuid.UUID) error
	Timeout() time.Duration
}

// Worker works upkeep jobs: a busy channel's waits, a failed one ends its
// run. The run of a job lost with its process ends with the deadline of
// the workflow's step (module.Upkeep.EndUpkeep).
type Worker struct {
	river.WorkerDefaults[args]
	keeper   Keeper
	busyWait time.Duration
}

// NewWorker returns the worker of upkeep jobs.
func NewWorker(k Keeper, busyWait time.Duration) *Worker {
	return &Worker{keeper: k, busyWait: busyWait}
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[args]) error {
	err := w.keeper.Keep(ctx, upkeep.Job(job.Args))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, runs.ErrBusy):
		return river.JobSnooze(w.busyWait)
	}
	return errors.Join(err, w.keeper.Abandon(context.WithoutCancel(ctx), job.Args.RunID))
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[args]) time.Duration { return w.keeper.Timeout() }
