// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs moves workflow runs on River (ADR 0037, "Durable
// state"): the job workflows.advance names a run, is enqueued in the
// transaction that leaves the run running, and runs its next steps on the
// module's queue in the api, which holds what the steps call.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// QueueName is the River queue of workflow runs.
const QueueName = "workflows"

// Kind is the River kind of a run's job.
const Kind = "workflows.advance"

// Timeout bounds one job; a run that has more to do enqueues itself
// again, so no job holds its worker long.
const Timeout = 5 * time.Minute

// advanceArgs names the run, nothing of its data.
type advanceArgs struct {
	RunID uuid.UUID `json:"runId" river:"unique"`
}

// Kind implements river.JobArgs.
func (advanceArgs) Kind() string { return Kind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job waits per
// run (a second enqueue while one waits adds nothing), retried with
// River's backoff; the run's lock and its steps' effect ids make a job
// that runs twice act once.
func (advanceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRetryable},
	}}
}

// Queue inserts runs' jobs; the postgres store enqueues through it. The
// client is set once the api built it.
type Queue struct{ client *river.Client[pgx.Tx] }

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// EnqueueTx inserts the job of a run in tx.
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	if q == nil || q.client == nil {
		return errors.New("workflows/jobs: the queue has no client yet")
	}
	if _, err := q.client.InsertTx(ctx, tx, advanceArgs{RunID: runID}, nil); err != nil {
		return fmt.Errorf("insert workflow run job: %w", err)
	}
	return nil
}

// Advancer is what the worker needs of the runs.
type Advancer interface {
	Advance(ctx context.Context, runID uuid.UUID) error
}

// Worker advances runs.
type Worker struct {
	river.WorkerDefaults[advanceArgs]
	runs Advancer
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[advanceArgs]) error {
	return w.runs.Advance(ctx, job.Args.RunID)
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[advanceArgs]) time.Duration { return Timeout }

// AddWorker registers the worker of runs.
func AddWorker(registry *periodic.Registry, runs Advancer) {
	periodic.AddWorker(registry, &Worker{runs: runs})
}
