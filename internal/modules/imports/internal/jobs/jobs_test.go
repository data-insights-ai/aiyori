// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// steps is a Stepper whose step queues what next names, through queue.
type steps struct {
	queue *Queue
	next  []uuid.UUID
	ran   []uuid.UUID
}

func (s *steps) Step(ctx context.Context, id uuid.UUID) error {
	s.ran = append(s.ran, id)
	for _, n := range s.next {
		if err := s.queue.EnqueueTx(ctx, nil, n); err != nil {
			return err
		}
	}
	return nil
}

// errNoDatabase is what refusingTx answers every query with.
var errNoDatabase = errors.New("no database")

// refusingTx is a transaction that refuses every statement, so an
// insert gets as far as the database only once River accepted it.
type refusingTx struct{ pgx.Tx }

func (refusingTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errNoDatabase
}

func (refusingTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errNoDatabase
}

func (refusingTx) QueryRow(context.Context, string, ...any) pgx.Row { return refusingRow{} }

// Conn has no connection; River's driver then uses its default mode.
func (refusingTx) Conn() *pgx.Conn { return nil }

type refusingRow struct{}

func (refusingRow) Scan(...any) error { return errNoDatabase }

// River takes a step's options: the insert reaches the database. Its
// uniqueness covers the running job, so one job of an import waits or
// runs at a time, on its own queue.
func TestRiverTakesAStepsOptions(t *testing.T) {
	opts := stepArgs{}.InsertOpts()
	if opts.Queue != QueueName || !opts.UniqueOpts.ByArgs || !slices.Contains(opts.UniqueOpts.ByState, rivertype.JobStateRunning) {
		t.Errorf("insert options %+v", opts)
	}
	client, err := river.NewClient(riverpgxv5.New(nil), &river.Config{SkipUnknownJobCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	q := &Queue{}
	q.Use(client)
	if err := q.EnqueueTx(t.Context(), refusingTx{}, uuid.NewV7()); !errors.Is(err, errNoDatabase) {
		t.Errorf("River refused the step: %v", err)
	}
}

// An insert River skipped for the import's running job is a conflict,
// as nothing would carry the import on; a waiting job is enough.
func TestAStepSkippedForARunningJobIsAConflict(t *testing.T) {
	skipped := func(s rivertype.JobState) *rivertype.JobInsertResult {
		return &rivertype.JobInsertResult{Job: &rivertype.JobRow{State: s}, UniqueSkippedAsDuplicate: true}
	}
	if err := queued(skipped(rivertype.JobStateRunning)); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("running: %v", err)
	}
	for _, s := range []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStateRetryable, rivertype.JobStateScheduled} {
		if err := queued(skipped(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if err := queued(&rivertype.JobInsertResult{Job: &rivertype.JobRow{State: rivertype.JobStateAvailable}}); err != nil {
		t.Errorf("inserted: %v", err)
	}
}

// A step that queues its own import's next step runs again (snoozed, no
// attempt used); one that queues nothing ends; queuing another import
// inserts a job, which a queue without a client refuses.
func TestAStepGoesOnBySnoozing(t *testing.T) {
	id := uuid.NewV7()
	job := &river.Job[stepArgs]{JobRow: &rivertype.JobRow{}, Args: stepArgs{ImportID: id}}
	s := &steps{queue: &Queue{}, next: []uuid.UUID{id}}
	w := NewWorker(s)
	if _, ok := errors.AsType[*river.JobSnoozeError](w.Work(t.Context(), job)); !ok || !slices.Equal(s.ran, []uuid.UUID{id}) {
		t.Errorf("a step with more to do did not snooze (ran %v)", s.ran)
	}
	s.next = nil
	if err := w.Work(t.Context(), job); err != nil {
		t.Errorf("a finished step: %v", err)
	}
	s.next = []uuid.UUID{uuid.NewV7()}
	if err := w.Work(t.Context(), job); err == nil {
		t.Error("a queue without a client took another import's step")
	}
	if w.Timeout(nil) != Timeout {
		t.Error("timeout")
	}
	for errs, want := range map[int]time.Duration{0: 30 * time.Second, 3: 2 * time.Minute, 24: maxRetryDelay} {
		job.Errors = make([]rivertype.AttemptError, errs)
		before := time.Now()
		next := w.NextRetry(job)
		if next.Before(before.Add(want)) || next.After(time.Now().Add(want)) {
			t.Errorf("after %d errors the retry waits %v, want %v", errs, next.Sub(before), want)
		}
	}
}

type forgetter struct{ walks int }

func (f *forgetter) ForgetGone(context.Context) (int, error) {
	f.walks++
	return 0, nil
}

type scheduler map[string]time.Duration

func (s scheduler) Every(name string, every time.Duration, task periodic.Task) {
	s[name] = every
	_ = task(context.Background())
}

// The walk over what imports gave is scheduled daily, and its task walks.
func TestTheWalkOverWhatImportsGaveRunsDaily(t *testing.T) {
	f, s := &forgetter{}, scheduler{}
	AddForgetGone(s, f)
	if s[ForgetGoneName] != 24*time.Hour || f.walks != 1 {
		t.Errorf("scheduled %v, %d walks", s, f.walks)
	}
}
