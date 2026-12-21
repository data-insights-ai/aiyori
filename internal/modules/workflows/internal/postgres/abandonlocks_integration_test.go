// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A sweep of an abandoned step that a retry holds the locks for waits,
// then sees the run go on with the step: it neither cancels the answer
// the retried run waits for nor ends its step.
func TestASweepWaitsForARetry(t *testing.T) {
	pool, store := open(t)
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	st := workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "agent", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runsAt.Add(time.Second),
	}
	if _, err := store.ClaimStep(t.Context(), r.ID, st); err != nil {
		t.Fatal(err)
	}
	failed := r
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runsAt.Add(time.Minute), runsAt.Add(time.Minute)
	if err := store.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	found, err := store.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 10)
	if err != nil || len(found) != 1 {
		t.Fatalf("abandoned %+v, %v", found, err)
	}

	retry := hold(t, pool)
	lockRuns(t, retry, w.ID)
	if _, err := retry.Exec(t.Context(), "UPDATE workflows.runs SET state = 'running', error = NULL, ended_at = NULL WHERE id = $1", r.ID); err != nil {
		t.Fatal(err)
	}
	end := st
	end.State, end.Error, end.EndedAt = workflows.StepFailed, failed.Error, runsAt.Add(2*time.Minute)
	var settled bool
	cancels := 0
	waitFor(t, pool, retry, func() {
		settled, err = store.SettleAbandoned(context.Background(), found[0], end, func(context.Context) error { cancels++; return nil })
	})
	if err != nil || settled || cancels != 0 {
		t.Errorf("settled %v, %v, %d cancels; want the retried run's answer and step left", settled, err, cancels)
	}
	steps, err := store.RunSteps(t.Context(), r.ID)
	if err != nil || len(steps) != 1 || steps[0].State != workflows.StepRunning {
		t.Errorf("steps %+v, %v; want the step running", steps, err)
	}
}
