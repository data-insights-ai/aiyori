// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A step's effect is audited with the move that keeps its outcome: a
// move refused, as the run moved meanwhile, records nothing, so the job
// that acts again records it once.
func TestAStepsEffectIsAuditedWithItsMove(t *testing.T) {
	pool, _ := testdb.New(t)
	rec := &audittest.Recorder{}
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, rec)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	ev := workflows.RunEventOf(r)
	ev.Acted = []audit.Entry{{Action: audit.WorkflowStepActed, Target: "workflow-runs/" + r.ID.String(), Outcome: audit.OutcomeSuccess}}
	stale := r
	stale.UpdatedAt = r.UpdatedAt.Add(-time.Second)
	next := r
	next.UpdatedAt = r.UpdatedAt.Add(time.Second)
	if err := store.MoveRun(t.Context(), next, stale, nil, ev); !errors.Is(err, workflows.ErrConflict) {
		t.Fatalf("a move from a stale read: %v", err)
	}
	if got := rec.Entries(); len(got) != 0 {
		t.Fatalf("a refused move audited %+v", got)
	}
	if err := store.MoveRun(t.Context(), next, r, nil, ev); err != nil {
		t.Fatal(err)
	}
	if got := rec.Actions(); len(got) != 1 || got[0] != audit.WorkflowStepActed {
		t.Errorf("audited %v; want the step once", got)
	}
}
