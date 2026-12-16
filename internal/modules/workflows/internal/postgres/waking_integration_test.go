// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An answer that comes while the step that asked moves its run to wait
// wakes the run once the move committed: the wake waits for the run's row
// and reads the move's outcome, so the answer is not left for the
// deadline.
func TestAWakeWaitsForTheMoveToWaitAndWakesTheRun(t *testing.T) {
	pool, _ := testdb.New(t)
	q := &workflowstest.Queue{}
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), q, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	effect := uuid.NewV7()
	if _, err := store.ClaimStep(t.Context(), r.ID, workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "ask", State: workflows.StepRunning, EffectID: effect, StartedAt: runsAt,
	}); err != nil {
		t.Fatal(err)
	}
	q.Enqueued()
	moving := hold(t, pool)
	const toWait = "UPDATE workflows.runs SET state = 'waiting', wait_until = $2 WHERE id = $1"
	if _, err := moving.Exec(t.Context(), toWait, r.ID, runsAt.Add(7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var woke bool
	var wakeErr error
	waitFor(t, pool, moving, func() {
		woke, wakeErr = store.WakeStep(context.Background(), effect, runsAt.Add(time.Minute))
	})
	got, err := store.Run(t.Context(), r.ID)
	if wakeErr != nil || err != nil || !woke || got.State != workflows.RunRunning || !got.WaitUntil.IsZero() {
		t.Fatalf("after the move: woke %v (%v), run %+v (%v); want it running again", woke, wakeErr, got, err)
	}
	if ids := q.Enqueued(); len(ids) != 1 || ids[0] != r.ID {
		t.Errorf("enqueued %v; want the run's job", ids)
	}
}
