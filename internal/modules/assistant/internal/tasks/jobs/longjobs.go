// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the tasks part's adapter on River: the turns of a connector's
// long job (LongJobQueue, LongJobWorker) and LongJobSweeper, which ends
// the long jobs whose River job is gone.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
)

// LongJobQueue enqueues the turns of connectors' long jobs on the shared River client.
type LongJobQueue struct{ *queue.Client }

// LongJobKind is the River kind of following a connector's long job (an
// MCP task): the job snoozes for the server's interval after each status,
// so it outlives restarts of the api and the work role.
const LongJobKind = "assistant.long_job"

// longJobArgs names the assistant's long job (internal/tasks) and the answer that
// shows it, which keeps the answer live for the sweep (Queue.Live).
type longJobArgs struct {
	TaskID  uuid.UUID `json:"taskId" river:"unique"`
	ReplyID uuid.UUID `json:"replyId"`
}

// Kind implements river.JobArgs.
func (longJobArgs) Kind() string { return LongJobKind }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per long job.
func (longJobArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Name, MaxAttempts: queue.MaxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// EnqueueLongJob implements assistant.LongJobQueue: the first status is
// asked after the server's interval.
func (q *LongJobQueue) EnqueueLongJob(ctx context.Context, id, replyID uuid.UUID, after time.Duration) error {
	opts := &river.InsertOpts{ScheduledAt: time.Now().Add(max(after, 0))}
	if err := q.Insert(ctx, longJobArgs{TaskID: id, ReplyID: replyID}, opts); err != nil {
		return fmt.Errorf("insert long job: %w", err)
	}
	return nil
}

// Follower is what the worker needs of assistant.LongJobs.
type Follower interface {
	Follow(ctx context.Context, id uuid.UUID) (again time.Duration, err error)
	Abandon(ctx context.Context, id uuid.UUID) error
}

// LongJobWorker works the long jobs: each turn asks once and snoozes
// until the next, which River does not count as an attempt.
type LongJobWorker struct {
	river.WorkerDefaults[longJobArgs]
	follower Follower
}

// NewLongJobWorker returns the worker of long jobs.
func NewLongJobWorker(f Follower) *LongJobWorker { return &LongJobWorker{follower: f} }

// Work implements river.Worker.
func (w *LongJobWorker) Work(ctx context.Context, job *river.Job[longJobArgs]) error {
	again, err := w.follower.Follow(ctx, job.Args.TaskID)
	switch {
	case err == nil && again > 0:
		return river.JobSnooze(again)
	case err != nil && job.Attempt >= job.MaxAttempts:
		return errors.Join(err, w.follower.Abandon(context.WithoutCancel(ctx), job.Args.TaskID))
	}
	return err
}

// Timeout implements river.Worker: one status, or one result, of a server.
func (w *LongJobWorker) Timeout(*river.Job[longJobArgs]) time.Duration { return 2 * time.Minute }
