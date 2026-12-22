// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs writes legal holds' exports on River, a step at a time per
// api replica: an export's one job writes for the step's budget and runs
// again at once (snoozed) until the export is complete. Only the api holds the key of the blob store the exports
// are in, so the work role's River client never fetches this queue.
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

// QueueName is the River queue of exports.
const QueueName = "holds"

// Kind is the River kind of an export's job.
const Kind = "holds.export"

// Timeout bounds one step. It stays below River's rescue of stuck jobs (an
// hour), so a running step is never taken for stuck, and leaves the part
// a step ends after its budget room (export.Budget).
const Timeout = 30 * time.Minute

// maxAttempts is how often an export's job is tried when a step fails or
// the api stops, counted over the whole export, as it is one job; a retry
// goes on from the last saved step. An export whose job ended before it is
// queued again (export.Service.Resume); which failures end the export is
// export.MaxFailures.
const maxAttempts = 25

// exportArgs names the export, nothing of its content.
type exportArgs struct {
	ExportID uuid.UUID `json:"exportId" river:"unique"`
}

// Kind implements river.JobArgs.
func (exportArgs) Kind() string { return Kind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job of an export
// waits or runs at a time.
func (exportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{
		ByArgs: true,
		ByState: []rivertype.JobState{
			rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
		},
	}}
}

// Queue inserts export jobs; it implements the postgres store's Queue. The
// client is set once it is built.
type Queue struct{ client *river.Client[pgx.Tx] }

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// EnqueueTx inserts the job of an export in tx.
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, exportID uuid.UUID) error {
	if q.client == nil {
		return errors.New("holds/jobs: the queue has no client yet")
	}
	if _, err := q.client.InsertTx(ctx, tx, exportArgs{ExportID: exportID}, nil); err != nil {
		return fmt.Errorf("insert export job: %w", err)
	}
	return nil
}

// Runner is what the worker needs of the export part.
type Runner interface {
	// Run writes a step and says whether there is another.
	Run(ctx context.Context, id uuid.UUID) (again bool, err error)
}

// Worker writes exports.
type Worker struct {
	river.WorkerDefaults[exportArgs]
	runs Runner
}

// Work implements river.Worker: while there is another step the job runs
// again at once, without using up an attempt.
func (w *Worker) Work(ctx context.Context, job *river.Job[exportArgs]) error {
	again, err := w.runs.Run(ctx, job.Args.ExportID)
	if err == nil && again {
		return river.JobSnooze(0)
	}
	return err
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[exportArgs]) time.Duration { return Timeout }

// maxRetryDelay caps the wait before a retry: River's default grows with
// the job's errors, which here add up over the whole export.
const maxRetryDelay = 5 * time.Minute

// NextRetry implements river.Worker: 30 s more per recorded error, at most
// maxRetryDelay.
func (w *Worker) NextRetry(job *river.Job[exportArgs]) time.Time {
	return time.Now().Add(min(time.Duration(len(job.Errors)+1)*30*time.Second, maxRetryDelay))
}

// AddWorker registers the worker of exports.
func AddWorker(registry *periodic.Registry, runs Runner) {
	periodic.AddWorker(registry, &Worker{runs: runs})
}
