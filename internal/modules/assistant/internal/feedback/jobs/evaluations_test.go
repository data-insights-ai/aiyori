// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type evaluations struct {
	err       error
	got       []uuid.UUID
	abandoned []uuid.UUID
}

func (e *evaluations) Evaluate(_ context.Context, id uuid.UUID) error {
	e.got = append(e.got, id)
	return e.err
}

func (e *evaluations) Abandon(_ context.Context, id uuid.UUID) error {
	e.abandoned = append(e.abandoned, id)
	return nil
}

func (*evaluations) Timeout() time.Duration { return time.Hour }

// An evaluation's job names it only, is enqueued once on its own
// queue, tries again on a failure and closes it after its last attempt.
func TestAnEvaluationsJobAnswersItOrGivesUp(t *testing.T) {
	if opts := (evaluationArgs{}).InsertOpts(); opts.Queue != EvaluationQueueName || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != queue.MaxAttempts {
		t.Errorf("%+v", opts)
	}
	id := uuid.NewV7()
	at := func(attempt int) *river.Job[evaluationArgs] {
		return &river.Job[evaluationArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: queue.MaxAttempts}, Args: evaluationArgs{EvaluationID: id}}
	}
	e := &evaluations{}
	w := NewEvaluationWorker(e)
	if err := w.Work(t.Context(), at(1)); err != nil || len(e.got) != 1 || e.got[0] != id {
		t.Errorf("%v, %v", err, e.got)
	}
	e.err = errors.New("database down")
	if err := w.Work(t.Context(), at(1)); err == nil || len(e.abandoned) != 0 {
		t.Errorf("first attempt: %v, abandoned %v", err, e.abandoned)
	}
	if err := w.Work(t.Context(), at(queue.MaxAttempts)); err == nil || len(e.abandoned) != 1 {
		t.Errorf("last attempt: %v, abandoned %v", err, e.abandoned)
	}
	// A stop of the work role is no failed attempt.
	e.err = errors.Join(runs.ErrInterrupted, context.Canceled)
	snooze, ok := errors.AsType[*river.JobSnoozeError](w.Work(t.Context(), at(queue.MaxAttempts)))
	if !ok || snooze.Duration != 0 || len(e.abandoned) != 1 {
		t.Errorf("interrupted: %v, abandoned %v", snooze, e.abandoned)
	}
	if w.Timeout(at(1)) != time.Hour {
		t.Error("timeout")
	}
	if err := (&EvaluationQueue{}).EnqueueEvaluation(t.Context(), id); err == nil {
		t.Error("a queue without client enqueued")
	}
}
