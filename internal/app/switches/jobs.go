// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/bds421/rho-kit/resilience/v2/retry"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Work are the queues and periodic tasks of a job client, each by the
// module whose work it is; a module's cleanup task is nobody's, so it
// runs whatever a switch says.
type Work struct {
	queues map[string]string
	tasks  map[string]string
}

// NewWork is work that no module owns yet.
func NewWork() *Work { return &Work{queues: map[string]string{}, tasks: map[string]string{}} }

// Register has register add owner's work to r and records the queues and
// tasks it added as owner's, but its cleanups (module.Work.Cleanups),
// which delete data at its time to live.
func (w *Work) Register(r *periodic.Registry, owner string, register func(*periodic.Registry), cleanups ...string) error {
	queues, tasks := r.Queues(), r.Tasks()
	register(r)
	var errs []error
	for _, q := range r.Queues() {
		if !slices.Contains(queues, q) {
			errs = append(errs, w.Queue(q, owner))
		}
	}
	for _, t := range r.Tasks() {
		if !slices.Contains(tasks, t) && !slices.Contains(cleanups, t) {
			w.tasks[t] = owner
		}
	}
	return errors.Join(errs...)
}

// Queue records queue as owner's, for a queue the registry is told of
// apart from its workers. A queue is one module's: another's claim is an
// error, as its switch would pause the first's work.
func (w *Work) Queue(queue, owner string) error {
	if was, ok := w.queues[queue]; ok && was != owner {
		return fmt.Errorf("the queue %s is %s's and %s's", queue, was, owner)
	}
	w.queues[queue] = owner
	return nil
}

// queueClient is what Queues needs of River's client.
type queueClient interface {
	QueueGet(ctx context.Context, name string) (*rivertype.Queue, error)
	QueuePause(ctx context.Context, name string, opts *river.QueuePauseOpts) error
	QueueResume(ctx context.Context, name string, opts *river.QueuePauseOpts) error
}

var _ queueClient = (*river.Client[pgx.Tx])(nil)

// Stored is what Queues follows: the switches as the database has them,
// which every process agrees on (Set.Stored), never SWITCHED_OFF, which
// is one process's, so two processes never pause and resume one queue
// in turn.
type Stored interface {
	Stored(module string) bool
	Changed() <-chan struct{}
}

// Queues keeps the module queues of client paused while their module is
// switched off in the database, until ctx ends: at once and at every
// change the Set reads, whether a notification or its reread found it.
// A pause is River's own, kept in the database and seen by every client
// of the queue: a job waits in its order, spends no attempt and runs
// once the queue is resumed, and a job under way finishes. Only a queue
// the switches paused (pauses) is resumed; one an operator paused by hand
// stays as it is. A queue River has not created yet (its client is
// starting) is tried again with backoff.
func Queues(client queueClient, set Stored, pauses Pauses, work *Work, logger *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		for {
			changed := set.Changed()
			_ = retry.DoWith(ctx, retry.WorkerPolicy(), func(ctx context.Context) error {
				return reconcile(ctx, client, set, pauses, work)
			}, retry.WithOnRetry(func(err error, attempt int, delay time.Duration) {
				if !errors.Is(err, rivertype.ErrNotFound) {
					logger.LogAttrs(ctx, slog.LevelWarn, "pause the switched-off queues", slog.Any("error", err), slog.Int("attempt", attempt))
				}
			}))
			select {
			case <-ctx.Done():
				return nil
			case <-changed:
			}
		}
	}
}

// reconcile pauses each queue of a module that is off, recording it
// first, so that a process that stops between the two leaves a record of
// a queue still running, which the next resume puts right, never a pause
// without one; and it resumes each recorded queue whose module is on. A
// queue paused without a record is an operator's and is left alone.
func reconcile(ctx context.Context, client queueClient, set Stored, pauses Pauses, work *Work) error {
	recorded, err := pauses.Paused(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for queue, owner := range work.queues {
		switch on := set.Stored(owner); {
		case on && recorded[queue]:
			if err := client.QueueResume(ctx, queue, nil); err != nil {
				errs = append(errs, err)
				continue
			}
			errs = append(errs, pauses.Forget(ctx, queue))
		case !on && !recorded[queue]:
			errs = append(errs, pauseOne(ctx, client, pauses, queue, owner))
		case !on:
			// Recorded: paused again in case a stop came between record
			// and pause.
			errs = append(errs, client.QueuePause(ctx, queue, nil))
		}
	}
	return errors.Join(errs...)
}

// pauseOne pauses queue for owner's switch, unless an operator paused it.
func pauseOne(ctx context.Context, client queueClient, pauses Pauses, queue, owner string) error {
	q, err := client.QueueGet(ctx, queue)
	if err != nil {
		return err
	}
	if q.PausedAt != nil {
		return nil
	}
	if err := pauses.Record(ctx, queue, owner); err != nil {
		return err
	}
	return client.QueuePause(ctx, queue, nil)
}

// HoldBack is the River middleware that holds back the run of a
// switched-off module's periodic task, which waits in the queue it shares
// with the core's: it is snoozed, not failed, so it spends no attempt and
// runs once its module is on again. A run already under way finishes. A
// module's own queues are paused instead (Queues). Without set every
// module works (a test's client).
func HoldBack(set module.Switches, work *Work) rivertype.Middleware {
	return &holdBack{set: set, work: work}
}

type holdBack struct {
	river.MiddlewareDefaults
	set  module.Switches
	work *Work
}

// Work implements rivertype.WorkerMiddleware.
func (h *holdBack) Work(ctx context.Context, job *rivertype.JobRow, doInner func(context.Context) error) error {
	if task, ok := periodic.TaskOf(job); ok && h.set != nil {
		if owner := h.work.tasks[task]; owner != "" && !h.set.On(owner) {
			return river.JobSnooze(OffWait)
		}
	}
	return doInner(ctx)
}
