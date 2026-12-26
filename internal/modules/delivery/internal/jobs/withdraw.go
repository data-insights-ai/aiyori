// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// WithdrawKind is the River kind of the closing of a person's read alerts.
const WithdrawKind = "delivery.withdraw"

// gather is the span whose readings share one withdrawal, which goes at
// its end: browsers allow few.
const gather = 15 * time.Second

// withdrawArgs names the person whose read alerts to close, and the end of
// the span: a reading while a job runs belongs to the next one's.
type withdrawArgs struct {
	UserID uuid.UUID `json:"userId" river:"unique"`
	At     time.Time `json:"at" river:"unique"`
}

// Kind implements river.JobArgs.
func (withdrawArgs) Kind() string { return WithdrawKind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per person
// and span, tried again only when the database failed.
func (withdrawArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}

// Withdraw implements delivery.Withdrawals, in the transaction of ctx.
func (q *Queue) Withdraw(ctx context.Context, userID uuid.UUID) error {
	if q.client == nil {
		return errors.New("delivery/jobs: the queue has no client yet")
	}
	tx, ok := pgxbackend.TxFromContext(ctx)
	if !ok {
		return errors.New("delivery/jobs: Withdraw outside InTx")
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	at := now().UTC().Truncate(gather).Add(gather)
	if _, err := q.client.InsertTx(ctx, tx, withdrawArgs{UserID: userID, At: at}, &river.InsertOpts{ScheduledAt: at}); err != nil {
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
