// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs writes legal holds' exports on River, one at a time per
// api replica: only the api holds the key of the blob store the exports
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

// Timeout bounds one export. It stays below River's rescue of stuck jobs
// (an hour), so a running export is never taken for stuck; an export that
// needs longer fails, and the retention sweep fails one whose job died
// (export.Service.Expire).
const Timeout = 30 * time.Minute

// exportArgs names the export, nothing of its content.
type exportArgs struct {
	ExportID uuid.UUID `json:"exportId" river:"unique"`
}

// Kind implements river.JobArgs.
func (exportArgs) Kind() string { return Kind }

// InsertOpts implements river.JobArgsWithInsertOpts: one try, as a second
// would write the export again from the start; a failed one is asked for
// again.
func (exportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled},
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
	Run(ctx context.Context, id uuid.UUID) error
}

// Worker writes exports.
type Worker struct {
	river.WorkerDefaults[exportArgs]
	runs Runner
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[exportArgs]) error {
	return w.runs.Run(ctx, job.Args.ExportID)
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[exportArgs]) time.Duration { return Timeout }

// AddWorker registers the worker of exports.
func AddWorker(registry *periodic.Registry, runs Runner) {
	periodic.AddWorker(registry, &Worker{runs: runs})
}
