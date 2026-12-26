// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/callquestion"
)

type advancer struct{ ran []uuid.UUID }

func (a *advancer) Retire(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (a *advancer) Advance(_ context.Context, id uuid.UUID) error {
	a.ran = append(a.ran, id)
	return nil
}

// A run's job names the run only, waits on the module's queue, may be
// enqueued again while one runs (the run's next step), is retried, and
// stays short.
func TestARunsJobIsRetriedAndStaysShort(t *testing.T) {
	opts := advanceArgs{}.InsertOpts()
	if opts.Queue != QueueName || opts.MaxAttempts < 2 || opts.UniqueOpts.ByArgs {
		t.Errorf("insert options %+v", opts)
	}
	a := &advancer{}
	id := uuid.NewV7()
	w := &Worker{runs: a}
	err := w.Work(t.Context(), &river.Job[advanceArgs]{JobRow: &rivertype.JobRow{}, Args: advanceArgs{RunID: id}})
	if err != nil || !slices.Equal(a.ran, []uuid.UUID{id}) {
		t.Errorf("worked %v, %v", a.ran, err)
	}
	// A question a job noted counts as lost once no job can still post it.
	if w.Timeout(nil) != Timeout || Timeout >= callquestion.Posting {
		t.Errorf("a job may take %v, and post a question for %v", w.Timeout(nil), callquestion.Posting)
	}
	if err := (&Queue{}).EnqueueTx(t.Context(), nil, id); err == nil {
		t.Error("a queue without a client took a run")
	}
}

// A retirement waits RetireDelay, so a step's write still queued behind
// another lands before the job checks the workflow's row.
func TestARetirementWaitsItsDelay(t *testing.T) {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	opts := retireOpts(now)
	if !opts.ScheduledAt.Equal(now.Add(RetireDelay)) || RetireDelay < time.Minute || opts.Queue != QueueName || opts.UniqueOpts.ByArgs {
		t.Errorf("insert options %+v", opts)
	}
}
