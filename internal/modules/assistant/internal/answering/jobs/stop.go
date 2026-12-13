// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
)

// StopQueueName is the River queue of stopped answers, apart from the
// answers' own, so a stop never waits behind the runs it ends.
const StopQueueName = "assistant_stop"

// StopKind is the River kind of a stopped answer's job.
const StopKind = "assistant.stop"

// stopArgs names the stopped answer and its assistant.
type stopArgs struct {
	ReplyID     uuid.UUID `json:"replyId" river:"unique"`
	AssistantID uuid.UUID `json:"assistantId"`
}

// Kind implements river.JobArgs.
func (stopArgs) Kind() string { return StopKind }

// InsertOpts implements river.JobArgsWithInsertOpts: an answer stops once.
func (stopArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: StopQueueName, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueStopTx inserts in tx the job that ends a stopped answer's run;
// it implements chat's postgres.AnswerQueue.
func (q *AnswerQueue) EnqueueStopTx(ctx context.Context, tx pgx.Tx, j answers.StopJob) error {
	if err := q.InsertTx(ctx, tx, stopArgs{ReplyID: j.ReplyID, AssistantID: j.AssistantID}, nil); err != nil {
		return fmt.Errorf("insert stop job: %w", err)
	}
	return nil
}

// Stopper is what the worker needs of assistant.Answerer.
type Stopper interface {
	Stop(ctx context.Context, j answers.StopJob) error
}

// StopWorker works the jobs of stopped answers.
type StopWorker struct {
	river.WorkerDefaults[stopArgs]
	answers Stopper
}

// NewStopWorker returns the worker of stopped answers.
func NewStopWorker(answers Stopper) *StopWorker { return &StopWorker{answers: answers} }

// Work implements river.Worker.
func (w *StopWorker) Work(ctx context.Context, job *river.Job[stopArgs]) error {
	return w.answers.Stop(ctx, answers.StopJob{ReplyID: job.Args.ReplyID, AssistantID: job.Args.AssistantID})
}

// Timeout implements river.Worker: a few writes.
func (w *StopWorker) Timeout(*river.Job[stopArgs]) time.Duration { return time.Minute }
