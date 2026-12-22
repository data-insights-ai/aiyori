// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type runs struct {
	ran   []uuid.UUID
	again bool
	err   error
}

func (r *runs) Run(_ context.Context, id uuid.UUID) (bool, error) {
	r.ran = append(r.ran, id)
	return r.again, r.err
}

// An export's job names the export only and waits, also between tries, on
// its own queue once per export; a step runs within the bound River's
// rescue keeps clear of.
func TestAnExportIsQueuedOnce(t *testing.T) {
	opts := exportArgs{}.InsertOpts()
	if opts.Queue != QueueName || opts.MaxAttempts < 2 || !opts.UniqueOpts.ByArgs {
		t.Errorf("insert options %+v", opts)
	}
	for _, s := range []rivertype.JobState{rivertype.JobStateRunning, rivertype.JobStateRetryable} {
		if !slices.Contains(opts.UniqueOpts.ByState, s) {
			t.Errorf("a second job beside a %s one", s)
		}
	}
	if (&Worker{}).Timeout(nil) != Timeout || Timeout >= time.Hour {
		t.Error("timeout")
	}
	if err := (&Queue{}).EnqueueTx(t.Context(), nil, uuid.NewV7()); err == nil {
		t.Error("a queue without a client took an export")
	}
}

// The job runs again at once while there is another step, ends with the
// export and is tried again soon after a failure.
func TestTheJobWorksStepAfterStep(t *testing.T) {
	r := &runs{again: true}
	w := &Worker{runs: r}
	job := &river.Job[exportArgs]{JobRow: &rivertype.JobRow{Errors: make([]rivertype.AttemptError, 40)}, Args: exportArgs{ExportID: uuid.NewV7()}}
	err := w.Work(t.Context(), job)
	if snooze, ok := errors.AsType[*river.JobSnoozeError](err); !ok || snooze.Duration != 0 {
		t.Errorf("with another step: %v", err)
	}
	r.again = false
	if err := w.Work(t.Context(), job); err != nil {
		t.Errorf("after the last step: %v", err)
	}
	r.err = errors.New("down")
	if err := w.Work(t.Context(), job); !errors.Is(err, r.err) {
		t.Errorf("a failed step: %v", err)
	}
	if !slices.Equal(r.ran, []uuid.UUID{job.Args.ExportID, job.Args.ExportID, job.Args.ExportID}) {
		t.Errorf("worked %v", r.ran)
	}
	if wait := time.Until(w.NextRetry(job)); wait > maxRetryDelay {
		t.Errorf("after many errors it waits %v", wait)
	}
}
