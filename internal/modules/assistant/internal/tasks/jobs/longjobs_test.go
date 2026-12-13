// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type follower struct {
	again     time.Duration
	err       error
	abandoned int
}

func (f *follower) Follow(context.Context, uuid.UUID) (time.Duration, error) { return f.again, f.err }
func (f *follower) Abandon(context.Context, uuid.UUID) error                 { f.abandoned++; return nil }

func longJob(attempt int) *river.Job[longJobArgs] {
	return &river.Job[longJobArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: queue.MaxAttempts},
		Args:   longJobArgs{TaskID: uuid.NewV7(), ReplyID: uuid.NewV7()},
	}
}

// A job still running snoozes for the server's interval, which uses no
// attempt; one that ended ends; the last failed attempt abandons it.
func TestALongJobSnoozesUntilItEnds(t *testing.T) {
	f := &follower{again: 3 * time.Second}
	err := NewLongJobWorker(f).Work(t.Context(), longJob(1))
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); !ok || snooze.Duration != 3*time.Second {
		t.Fatalf("running: %v", err)
	}
	f.again = 0
	if err := NewLongJobWorker(f).Work(t.Context(), longJob(1)); err != nil {
		t.Fatalf("ended: %v", err)
	}
	f.err = errors.New("database down")
	if err := NewLongJobWorker(f).Work(t.Context(), longJob(1)); err == nil || f.abandoned != 0 {
		t.Fatalf("first failure: %v, abandoned %d", err, f.abandoned)
	}
	if err := NewLongJobWorker(f).Work(t.Context(), longJob(queue.MaxAttempts)); err == nil || f.abandoned != 1 {
		t.Fatalf("last failure: %v, abandoned %d", err, f.abandoned)
	}
}
