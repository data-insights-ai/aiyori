// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"testing"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type scriptRuns struct{ got []bool }

func (s *scriptRuns) Run(_ context.Context, _ uuid.UUID, retry bool) error {
	s.got = append(s.got, retry)
	return nil
}

// A script's job is on its own queue and tells a retry apart, so a
// script that may have run is not run again.
func TestASandboxJobTellsARetryApart(t *testing.T) {
	if opts := (sandboxArgs{}).InsertOpts(); opts.Queue != SandboxQueueName || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != 2 {
		t.Errorf("%+v", opts)
	}
	s := &scriptRuns{}
	w := NewSandboxWorker(s)
	for attempt := 1; attempt <= 2; attempt++ {
		job := &river.Job[sandboxArgs]{JobRow: &rivertype.JobRow{Attempt: attempt}, Args: sandboxArgs{RunID: uuid.NewV7()}}
		if err := w.Work(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.got) != 2 || s.got[0] || !s.got[1] {
		t.Errorf("retries %v", s.got)
	}
	if w.Timeout(nil) <= runs.MaxResources.Timeout {
		t.Error("the job ends before its script")
	}
	if err := (&SandboxQueue{}).EnqueueSandboxTx(t.Context(), nil, uuid.NewV7()); err == nil {
		t.Error("a queue without client enqueued")
	}
}
