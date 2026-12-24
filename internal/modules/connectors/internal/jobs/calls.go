// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// CallQueueName is the River queue of the calls workflows' steps make,
// apart from QueueName, so an import does not hold them up; CallWorkers
// is how many go out at a time.
const (
	CallQueueName = "connector_calls"
	CallWorkers   = 4
)

// CallKind is the River kind of a call of a remote server's tool: the api
// enqueues it, the work role, which opens the connection's tokens, makes it.
const CallKind = "connectors.call"

// callArgs names the call; its input stays in the store.
type callArgs struct {
	CallID uuid.UUID `json:"callId" river:"unique"`
	// Yes is the digest of the question the call has its yes for, "" while
	// it has none: a yes may come before the job that asked ended.
	Yes string `json:"yes,omitzero" river:"unique"`
}

// Kind implements river.JobArgs.
func (callArgs) Kind() string { return CallKind }

// InsertOpts implements river.JobArgsWithInsertOpts: a call waits or runs
// once per yes.
func (callArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: CallQueueName, MaxAttempts: MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: open}}
}

// EnqueueCall implements connectors.Queue.
func (q *Queue) EnqueueCall(ctx context.Context, callID uuid.UUID, yes string) error {
	if q.client == nil {
		return errors.New("connectors/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, callArgs{CallID: callID, Yes: yes}, nil); err != nil {
		return fmt.Errorf("insert call job: %w", err)
	}
	return nil
}

// Caller is what the worker needs of connectors.Runtime.
type Caller interface {
	RunCall(ctx context.Context, id uuid.UUID) error
	FailCall(ctx context.Context, id uuid.UUID) error
}

// CallWorker works call jobs; the last failed attempt gives the call up.
type CallWorker struct {
	river.WorkerDefaults[callArgs]
	caller Caller
}

// NewCallWorker returns the worker of call jobs.
func NewCallWorker(caller Caller) *CallWorker { return &CallWorker{caller: caller} }

// Work implements river.Worker.
func (w *CallWorker) Work(ctx context.Context, job *river.Job[callArgs]) error {
	err := w.caller.RunCall(ctx, job.Args.CallID)
	if err != nil && job.Attempt >= job.MaxAttempts {
		return errors.Join(err, w.caller.FailCall(context.WithoutCancel(ctx), job.Args.CallID))
	}
	return err
}

// Timeout implements river.Worker.
func (w *CallWorker) Timeout(*river.Job[callArgs]) time.Duration { return connectors.CallTimeout }
