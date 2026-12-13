// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs runs the steps of imports on River: one job per import,
// which reads for at most the step budget and, when the transaction that
// saves how far it came queues the next step (steps.Steps.Step),
// runs again at once (snoozed) instead of inserting a second job. The api works them, as
// only it holds the key of the blob store the archives are in; the work
// role's River client never fetches this queue.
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

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// QueueName is the River queue of import steps; one step runs at a time
// on each api replica.
const QueueName = "imports"

// Kind is the River kind of a step.
const Kind = "imports.step"

// Timeout bounds one step. It stays below River's rescue of stuck jobs
// (two minutes past the work role's longest timeout), so a step is never
// taken for stuck while it runs; the step budget leaves it room to save.
const Timeout = time.Minute

// maxAttempts is how often an import's job is tried when the
// infrastructure fails or the api stops mid-step, counted over the whole
// import, as it is one job; a retry goes on from the last saved line.
// After the last the import goes quiet and shows as interrupted.
const maxAttempts = 25

// stepArgs names the import, nothing of its content.
type stepArgs struct {
	ImportID uuid.UUID `json:"importId" river:"unique"`
}

// Kind implements river.JobArgs.
func (stepArgs) Kind() string { return Kind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job of an
// import waits or runs at a time. River requires the running state
// among these, so a running step continues by snoozing (Worker.Work).
func (stepArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{
		ByArgs: true,
		ByState: []rivertype.JobState{
			rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning,
			rivertype.JobStateScheduled,
		},
	}}
}

// Queue inserts steps; it implements the postgres store's Queue. The
// client is set once it is built.
type Queue struct{ client *river.Client[pgx.Tx] }

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// EnqueueTx inserts the next step of an import in tx; within that
// import's own running step it marks the step to run again instead.
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, importID uuid.UUID) error {
	if c, ok := ctx.Value(stepKey{}).(*continuation); ok && c.importID == importID {
		c.again = true
		return nil
	}
	if q.client == nil {
		return errors.New("imports/jobs: the queue has no client yet")
	}
	res, err := q.client.InsertTx(ctx, tx, stepArgs{ImportID: importID}, nil)
	if err != nil {
		return fmt.Errorf("insert import step: %w", err)
	}
	return queued(res)
}

// queued refuses an insert River skipped for the import's job that
// still runs (a step that just ended, or one dead until River rescues
// it): nothing would carry the import on, so the caller's transaction
// rolls back with a conflict. A job that waits will run, which is enough.
func queued(res *rivertype.JobInsertResult) error {
	if res.UniqueSkippedAsDuplicate && res.Job != nil && res.Job.State == rivertype.JobStateRunning {
		return fmt.Errorf("%w: the import's previous step is still finishing; try again in a minute", imports.ErrConflict)
	}
	return nil
}

// Stepper is what the worker needs of the import's steps (steps.Steps).
type Stepper interface {
	Step(ctx context.Context, id uuid.UUID) error
}

// Worker works the steps.
type Worker struct {
	river.WorkerDefaults[stepArgs]
	steps Stepper
}

// NewWorker returns the worker of steps.
func NewWorker(steps Stepper) *Worker { return &Worker{steps: steps} }

// stepKey marks the context of a running step (continuation).
type stepKey struct{}

// continuation records that a running step queued its own import's next
// step. It is set inside the step's transaction; a step whose
// transaction failed returns that error, which River retries, so again
// counts only after a step that ended without one.
type continuation struct {
	importID uuid.UUID
	again    bool
}

// Work implements river.Worker: a step that queued its successor runs
// again at once, without using up an attempt.
func (w *Worker) Work(ctx context.Context, job *river.Job[stepArgs]) error {
	c := &continuation{importID: job.Args.ImportID}
	if err := w.steps.Step(context.WithValue(ctx, stepKey{}, c), job.Args.ImportID); err != nil {
		return err
	}
	if c.again {
		return river.JobSnooze(0)
	}
	return nil
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[stepArgs]) time.Duration { return Timeout }

// maxRetryDelay caps the wait before a retry. River's default grows with
// the job's errors, which here add up over the whole import, so a late
// retry would wait for days while Start, finding that job waiting, does
// nothing; a step goes on from its last saved line, so retrying soon is
// safe.
const maxRetryDelay = 5 * time.Minute

// NextRetry implements river.Worker: 30 s more per recorded error, at
// most maxRetryDelay.
func (w *Worker) NextRetry(job *river.Job[stepArgs]) time.Time {
	return time.Now().Add(min(time.Duration(len(job.Errors)+1)*30*time.Second, maxRetryDelay))
}

// Forgetter forgets what imports gave messages that are gone
// (imports.Service.ForgetGone).
type Forgetter interface {
	ForgetGone(ctx context.Context) (int, error)
}

// ForgetGoneName is the daily walk over what imports gave, ForgetGoneEvery
// how often it runs: once a day, by the work role's leading client.
const (
	ForgetGoneName  = "imports.forget_gone"
	ForgetGoneEvery = 24 * time.Hour
)

// AddWorker registers the worker of steps, on the api's queue.
func AddWorker(registry *periodic.Registry, steps Stepper) {
	periodic.AddWorker(registry, NewWorker(steps))
}

// Scheduler runs periodic tasks: the work role's registry, whose client
// leads. The api's client never leads, so a task on its registry would
// never run.
type Scheduler interface {
	Every(name string, interval time.Duration, task periodic.Task)
}

// AddForgetGone schedules the daily walk of forget on the work role's
// registry.
func AddForgetGone(s Scheduler, forget Forgetter) {
	s.Every(ForgetGoneName, ForgetGoneEvery, ForgetGone(forget))
}

// ForgetGone is the walk's task.
func ForgetGone(forget Forgetter) periodic.Task {
	return func(ctx context.Context) error {
		_, err := forget.ForgetGone(ctx)
		return err
	}
}
