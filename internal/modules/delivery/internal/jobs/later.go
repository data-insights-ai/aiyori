// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs runs the delivery module's River jobs: web push's delayed
// pushes, a notification still unread after the person's push delay that
// goes to all their browsers even while they use Aiyori on another
// device, and the mails of digest confirmations, which no request waits
// for. Each job carries ids only; no loop polls for them.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// QueueName is the River queue of the delayed pushes.
const QueueName = "delivery_later"

// Kind is the River kind of a delayed push's job.
const Kind = "delivery.later"

// args is the push to send again: its ids, as the push part encodes them.
type args struct {
	Push []byte `json:"push" river:"unique"`
}

// Kind implements river.JobArgs.
func (args) Kind() string { return Kind }

// InsertOpts implements river.JobArgsWithInsertOpts: a push is scheduled
// once while it waits, so a job that hears it twice schedules one.
func (args) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}

// Queue schedules delayed pushes; it implements delivery.Later. The
// client is set once it is built.
type Queue struct {
	client *river.Client[pgx.Tx]
	// Now is the clock of the withdrawals' spans; nil is time.Now.
	Now func() time.Time
}

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// Schedule inserts the job of a push to run at at.
func (q *Queue) Schedule(ctx context.Context, at time.Time, push []byte) error {
	if q.client == nil {
		return errors.New("delivery/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, args{Push: push}, &river.InsertOpts{ScheduledAt: at}); err != nil {
		return fmt.Errorf("schedule push: %w", err)
	}
	return nil
}

// Worker sends a delayed push through run, the push part's Delayed.
type Worker struct {
	river.WorkerDefaults[args]
	run func(ctx context.Context, push []byte) error
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[args]) error {
	return w.run(ctx, job.Args.Push)
}

// AddWorker registers the worker of delayed pushes.
func AddWorker(registry *periodic.Registry, run func(ctx context.Context, push []byte) error) {
	periodic.AddWorker(registry, &Worker{run: run})
}
