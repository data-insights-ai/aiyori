// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs moves workflow runs on River (docs/explanation/workflows.md, "Durable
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

// InsertOpts implements river.JobArgsWithInsertOpts: retried with River's
// backoff, and not unique. A job enqueues its run's next step while it is
// at work itself, and River's uniqueness always counts a job at work, so
// it would drop that. The run's lock and its steps' effect ids make jobs
// that meet at one step act once.
func (advanceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: 10}
}

// idleOpts are the insert options of the sweep's job for an idle run: one
// per run until it ended, so sweeps while no worker runs add none.
func idleOpts() river.InsertOpts {
	opts := advanceArgs{}.InsertOpts()
	opts.UniqueOpts = river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable,
		rivertype.JobStateScheduled,
	}}
	return opts
}

// Queue inserts runs' jobs; the postgres store enqueues through it. The
// client is set once the api built it.
type Queue struct{ client *river.Client[pgx.Tx] }

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// EnqueueTx inserts the job of a run in tx.
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	return q.insert(ctx, tx, runID, advanceArgs{}.InsertOpts())
}

// RequeueTx inserts the job of a run the sweep found idle in tx, unless
// an earlier sweep's still waits or is at work.
func (q *Queue) RequeueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error {
	return q.insert(ctx, tx, runID, idleOpts())
}

func (q *Queue) insert(ctx context.Context, tx pgx.Tx, runID uuid.UUID, opts river.InsertOpts) error {
	if q == nil || q.client == nil {
		return errors.New("workflows/jobs: the queue has no client yet")
	}
	if _, err := q.client.InsertTx(ctx, tx, advanceArgs{RunID: runID}, &opts); err != nil {
		return fmt.Errorf("insert workflow run job: %w", err)
	}
	return nil
}

// RetireDelay is how long a retirement waits: a step that could not
// confirm its account stored may have a write still queued behind
// another, and the job's check of the workflow's row should come after.
const RetireDelay = time.Minute

// RetireTx inserts in tx the job that retires accountID unless
// workflowID has it, RetireDelay from now.
func (q *Queue) RetireTx(ctx context.Context, tx pgx.Tx, accountID, workflowID uuid.UUID) error {
	if q == nil || q.client == nil {
		return errors.New("workflows/jobs: the queue has no client yet")
	}
	args := retireArgs{AccountID: accountID, WorkflowID: workflowID}
	opts := retireOpts(time.Now())
	if _, err := q.client.InsertTx(ctx, tx, args, &opts); err != nil {
		return fmt.Errorf("insert workflow account job: %w", err)
	}
	return nil
}

// retireOpts are a retirement's insert options when enqueued at now.
func retireOpts(now time.Time) river.InsertOpts {
	opts := retireArgs{}.InsertOpts()
	opts.ScheduledAt = now.Add(RetireDelay)
	return opts
}

// RetireKind is the River kind of the job that retires a workflow
// service account its workflow does not have.
const RetireKind = "workflows.retire_account"

// retireArgs names the account and the workflow it was made for,
// nothing else.
type retireArgs struct {
	AccountID  uuid.UUID `json:"accountId"`
	WorkflowID uuid.UUID `json:"workflowId"`
}

// Kind implements river.JobArgs.
func (retireArgs) Kind() string { return RetireKind }

// InsertOpts implements river.JobArgsWithInsertOpts: retried with
// River's backoff until the account left its places and is disabled;
// each attempt does what is left. Not unique: one enqueued after another ran
// (the account was the workflow's then) must run too, and repeating one
// changes nothing.
func (retireArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: river.MaxAttemptsDefault}
}

// Runs is what the workers need of the runs.
type Runs interface {
	Advance(ctx context.Context, runID uuid.UUID) error
	Retire(ctx context.Context, accountID, workflowID uuid.UUID) error
}

// Worker advances runs.
type Worker struct {
	river.WorkerDefaults[advanceArgs]
	runs Runs
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[advanceArgs]) error {
	return w.runs.Advance(ctx, job.Args.RunID)
}

// Timeout implements river.Worker.
func (w *Worker) Timeout(*river.Job[advanceArgs]) time.Duration { return Timeout }

// RetireWorker retires workflow accounts their workflows do not have.
type RetireWorker struct {
	river.WorkerDefaults[retireArgs]
	runs Runs
}

// Work implements river.Worker.
func (w *RetireWorker) Work(ctx context.Context, job *river.Job[retireArgs]) error {
	return w.runs.Retire(ctx, job.Args.AccountID, job.Args.WorkflowID)
}

// Timeout implements river.Worker.
func (w *RetireWorker) Timeout(*river.Job[retireArgs]) time.Duration { return Timeout }

// AddWorker registers the workers of runs and of retired accounts.
func AddWorker(registry *periodic.Registry, runs Runs) {
	periodic.AddWorker(registry, &Worker{runs: runs})
	periodic.AddWorker(registry, &RetireWorker{runs: runs})
}
