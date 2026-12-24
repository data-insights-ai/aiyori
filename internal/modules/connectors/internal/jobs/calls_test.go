// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

type caller struct {
	err         error
	ran, failed []uuid.UUID
}

func (c *caller) RunCall(_ context.Context, id uuid.UUID) error {
	c.ran = append(c.ran, id)
	return c.err
}

func (c *caller) FailCall(_ context.Context, id uuid.UUID) error {
	c.failed = append(c.failed, id)
	return nil
}

// A call's job names the call alone, waits or runs once, and gives the
// call up after its last attempt.
func TestACallsJobGivesItUpAfterTheLastAttempt(t *testing.T) {
	if opts := (callArgs{}).InsertOpts(); opts.Queue != CallQueueName || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != MaxAttempts {
		t.Errorf("%+v", opts)
	}
	id := uuid.NewV7()
	at := func(attempt int) *river.Job[callArgs] {
		return &river.Job[callArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: MaxAttempts}, Args: callArgs{CallID: id}}
	}
	c := &caller{err: errors.New("server down")}
	w := NewCallWorker(c)
	if err := w.Work(t.Context(), at(1)); err == nil || len(c.ran) != 1 || c.ran[0] != id || len(c.failed) != 0 {
		t.Errorf("first attempt: %v, %+v", err, c)
	}
	if err := w.Work(t.Context(), at(MaxAttempts)); err == nil || len(c.failed) != 1 || c.failed[0] != id {
		t.Errorf("last attempt: %v, %+v", err, c)
	}
	if w.Timeout(at(1)) != connectors.CallTimeout {
		t.Error("timeout")
	}
	if err := (&Queue{}).EnqueueCall(t.Context(), id, ""); err == nil {
		t.Error("a queue without client enqueued")
	}
}
