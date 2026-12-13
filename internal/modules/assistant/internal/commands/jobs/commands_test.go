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

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type commands struct {
	err       error
	got       []uuid.UUID
	abandoned []uuid.UUID
}

func (c *commands) Answer(_ context.Context, id uuid.UUID) error {
	c.got = append(c.got, id)
	return c.err
}

func (c *commands) Abandon(_ context.Context, id uuid.UUID) error {
	c.abandoned = append(c.abandoned, id)
	return nil
}

func (*commands) Timeout() time.Duration { return time.Minute }

// A command's job names its run only, is enqueued once on the answers'
// queue, waits while its person is busy and closes the run after its
// last failed attempt; serve's worker works none.
func TestACommandsJobIsWorkedAsAnAnswersIs(t *testing.T) {
	if opts := (commandArgs{}).InsertOpts(); opts.Queue != queue.Name || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != queue.MaxAttempts {
		t.Errorf("%+v", opts)
	}
	run := uuid.NewV7()
	at := func(attempt int) *river.Job[commandArgs] {
		return &river.Job[commandArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: queue.MaxAttempts}, Args: commandArgs{RunID: run}}
	}
	c := &commands{}
	if err := NewCommandWorker(c, time.Second).Work(t.Context(), at(1)); err != nil || len(c.got) != 1 || c.got[0] != run {
		t.Errorf("%v, %v", err, c.got)
	}
	c.err = runs.ErrBusy
	if _, ok := errors.AsType[*river.JobSnoozeError](NewCommandWorker(c, time.Second).Work(t.Context(), at(queue.MaxAttempts))); !ok || len(c.abandoned) != 0 {
		t.Errorf("busy: abandoned %v", c.abandoned)
	}
	c.err = errors.New("database down")
	if err := NewCommandWorker(c, time.Second).Work(t.Context(), at(queue.MaxAttempts)); err == nil || len(c.abandoned) != 1 {
		t.Errorf("last attempt: %v, abandoned %v", err, c.abandoned)
	}
	if err := (&CommandQueue{}).EnqueueCommand(t.Context(), run); err == nil {
		t.Error("a queue without client enqueued")
	}
}
