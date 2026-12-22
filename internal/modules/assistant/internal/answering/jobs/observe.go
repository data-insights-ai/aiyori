// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
)

// ObserveKind is the River kind of an observer's job.
const ObserveKind = "assistant.observe"

// observeArgs is the job of the observer of a channel reading one new
// message. It is unique by its decision, so it is enqueued once; a job
// River runs again decides again on the same run, which adds up both
// calls.
type observeArgs struct {
	DecisionID   uuid.UUID `json:"decisionId" river:"unique"`
	MessageID    uuid.UUID `json:"messageId"`
	ChannelID    uuid.UUID `json:"channelId"`
	ThreadRootID uuid.UUID `json:"threadRootId"`
	AssistantID  uuid.UUID `json:"assistantId"`
	AuthorID     uuid.UUID `json:"authorId"`
}

// Kind implements river.JobArgs.
func (observeArgs) Kind() string { return ObserveKind }

// InsertOpts implements river.JobArgsWithInsertOpts: on the queue of
// answers, so observing shares its workers (AI_MAX_RUNS).
func (observeArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Name, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

func (a observeArgs) job() chat.ObserveJob {
	return chat.ObserveJob{
		DecisionID: a.DecisionID, MessageID: a.MessageID, ChannelID: a.ChannelID, ThreadRootID: a.ThreadRootID,
		AssistantID: a.AssistantID, AuthorID: a.AuthorID,
	}
}

// EnqueueObserveTx inserts j's job in tx.
func (q *AnswerQueue) EnqueueObserveTx(ctx context.Context, tx pgx.Tx, j chat.ObserveJob) error {
	err := q.InsertTx(ctx, tx, observeArgs{
		DecisionID: j.DecisionID, MessageID: j.MessageID, ChannelID: j.ChannelID, ThreadRootID: j.ThreadRootID,
		AssistantID: j.AssistantID, AuthorID: j.AuthorID,
	}, nil)
	if err != nil {
		return fmt.Errorf("insert observe job: %w", err)
	}
	return nil
}

// Observer is what the observe worker needs of assistant.Answerer.
type Observer interface {
	Observe(ctx context.Context, j chat.ObserveJob) error
	Timeout() time.Duration
}

// ObserveWorker works the observers' jobs.
type ObserveWorker struct {
	river.WorkerDefaults[observeArgs]
	observer Observer
	busyWait time.Duration
}

// NewObserveWorker returns the worker of observe jobs; a job of a
// channel with too many runs going waits busyWait and tries again.
func NewObserveWorker(observer Observer, busyWait time.Duration) *ObserveWorker {
	return &ObserveWorker{observer: observer, busyWait: busyWait}
}

// Work implements river.Worker. A job that fails for good leaves nothing
// open: no person asked, and no answer was opened.
func (w *ObserveWorker) Work(ctx context.Context, job *river.Job[observeArgs]) error {
	err := w.observer.Observe(ctx, job.Args.job())
	switch {
	case errors.Is(err, runs.ErrBusy):
		return river.JobSnooze(w.busyWait)
	case admission.Interrupted(ctx, err):
		// Not an attempt that failed, as an answer's (Worker.Work).
		return river.JobSnooze(0)
	}
	return err
}

// Timeout implements river.Worker.
func (w *ObserveWorker) Timeout(*river.Job[observeArgs]) time.Duration { return w.observer.Timeout() }
