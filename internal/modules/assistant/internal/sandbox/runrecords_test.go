// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// A person's runs are exported, and forgotten when the account goes or
// their retention ends; a forgotten run keeps its sums for billing.
func TestRunsNameWhoAskedOnlyAsLongAsNeeded(t *testing.T) {
	recorder := assistanttest.NewRuns()
	records := sandbox.NewRunRecords(recorder)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	start := time.Date(2016, 1, 4, 9, 0, 0, 0, time.UTC)
	for i, person := range []uuid.UUID{ada, ada, bob} {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, StartedAt: start.AddDate(i*5, 0, 0), Usage: runs.Usage{Model: "m", InputTokens: 10}}
		if _, err := recorder.StartRun(t.Context(), run, 100); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for run, err := range records.RunsBy(t.Context(), ada) {
		if err != nil || run.RequestedBy != ada {
			t.Fatalf("export: %+v, %v", run, err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("exported %d runs, want 2", n)
	}
	forgotten, err := records.ForgetBefore(t.Context(), start.AddDate(4, 0, 0))
	if err != nil || forgotten != 1 {
		t.Errorf("ForgetBefore = %d, %v; want the oldest", forgotten, err)
	}
	if err := records.Forget(t.Context(), bob); err != nil {
		t.Fatal(err)
	}
	for run := range records.RunsBy(t.Context(), bob) {
		t.Errorf("a deleted account still asked for %v", run.ID)
	}
}
