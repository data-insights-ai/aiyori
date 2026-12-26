// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// WithdrawKind is the River kind of the closing of a person's read alerts.
const WithdrawKind = "delivery.withdraw"

// gather is how long a withdrawal waits, so that conversations read one
// after the other close with one push: browsers allow few.
const gather = 15 * time.Second

// withdrawArgs names the person whose read alerts to close.
type withdrawArgs struct {
	UserID uuid.UUID `json:"userId" river:"unique"`
}

// Kind implements river.JobArgs.
func (withdrawArgs) Kind() string { return WithdrawKind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per person
// while it waits, tried again only when the database failed.
func (withdrawArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}

// Withdraw implements delivery.Withdrawals.
func (q *Queue) Withdraw(ctx context.Context, userID uuid.UUID) error {
	if q.client == nil {
		return errors.New("delivery/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, withdrawArgs{UserID: userID}, &river.InsertOpts{ScheduledAt: time.Now().Add(gather)}); err != nil {
		return fmt.Errorf("queue the withdrawal: %w", err)
	}
	return nil
}

// WithdrawWorker closes read alerts through run, the push part's Withdraw.
type WithdrawWorker struct {
	river.WorkerDefaults[withdrawArgs]
	run func(ctx context.Context, userID uuid.UUID) error
}

// Work implements river.Worker.
func (w *WithdrawWorker) Work(ctx context.Context, job *river.Job[withdrawArgs]) error {
	return w.run(ctx, job.Args.UserID)
}

// AddWithdrawWorker registers the worker of withdrawals.
func AddWithdrawWorker(registry *periodic.Registry, run func(ctx context.Context, userID uuid.UUID) error) {
	periodic.AddWorker(registry, &WithdrawWorker{run: run})
}
