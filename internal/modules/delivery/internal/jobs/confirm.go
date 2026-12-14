// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// ConfirmKind is the River kind of a digest confirmation's mail.
const ConfirmKind = "delivery.confirm"

// ConfirmAttempts is how often a confirmation's mail is tried: River's
// backoff spreads them over about a quarter of an hour.
const ConfirmAttempts = 5

// confirmArgs names the person whose confirmation link to mail; the
// link's token is made when it is sent and never stored in the job.
type confirmArgs struct {
	UserID uuid.UUID `json:"userId" river:"unique"`
}

// Kind implements river.JobArgs.
func (confirmArgs) Kind() string { return ConfirmKind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per person
// while it waits.
func (confirmArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: ConfirmAttempts, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled},
	}}
}

// Queue implements delivery.Confirmations.
func (q *Queue) Queue(ctx context.Context, userID uuid.UUID) error {
	if q.client == nil {
		return errors.New("delivery/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, confirmArgs{UserID: userID}, nil); err != nil {
		return fmt.Errorf("queue the confirmation: %w", err)
	}
	return nil
}

// ConfirmWorker mails a confirmation through run, the digest part's
// SendConfirmation; its error has River try again.
type ConfirmWorker struct {
	river.WorkerDefaults[confirmArgs]
	run func(ctx context.Context, userID uuid.UUID) error
}

// Work implements river.Worker.
func (w *ConfirmWorker) Work(ctx context.Context, job *river.Job[confirmArgs]) error {
	return w.run(ctx, job.Args.UserID)
}

// AddConfirmWorker registers the worker of confirmations.
func AddConfirmWorker(registry *periodic.Registry, run func(ctx context.Context, userID uuid.UUID) error) {
	periodic.AddWorker(registry, &ConfirmWorker{run: run})
}
