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
)

type runs struct{ ran []uuid.UUID }

func (r *runs) Run(_ context.Context, id uuid.UUID) error {
	r.ran = append(r.ran, id)
	return nil
}

// An export's job names the export only, waits on its own queue once per
// export, is tried once and runs within the bound River's rescue keeps
// clear of.
func TestAnExportIsQueuedOnceAndWorked(t *testing.T) {
	opts := exportArgs{}.InsertOpts()
	if opts.Queue != QueueName || opts.MaxAttempts != 1 || !opts.UniqueOpts.ByArgs || !slices.Contains(opts.UniqueOpts.ByState, rivertype.JobStateRunning) {
		t.Errorf("insert options %+v", opts)
	}
	r := &runs{}
	id := uuid.NewV7()
	w := &Worker{runs: r}
	err := w.Work(t.Context(), &river.Job[exportArgs]{JobRow: &rivertype.JobRow{}, Args: exportArgs{ExportID: id}})
	if err != nil || !slices.Equal(r.ran, []uuid.UUID{id}) {
		t.Errorf("worked %v, %v", r.ran, err)
	}
	if w.Timeout(nil) != Timeout || Timeout >= time.Hour {
		t.Error("timeout")
	}
	if err := (&Queue{}).EnqueueTx(t.Context(), nil, id); err == nil {
		t.Error("a queue without a client took an export")
	}
}
