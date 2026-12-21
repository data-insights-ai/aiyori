// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// asking starts a run of w whose first step, an agent step, asks and
// waits.
func asking(t *testing.T, s workflows.Store, w workflows.Workflow, key string) (workflows.Run, workflows.StepRun) {
	t.Helper()
	r, _, err := s.InsertRun(t.Context(), newRun(w, key, runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	st := workflows.StepRun{Path: "/steps/0", StepID: "a", Kind: "agent", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt}
	if _, err := s.ClaimStep(t.Context(), r.ID, st); err != nil {
		t.Fatal(err)
	}
	return r, st
}

// abandonedSteps: a step of a kind still running in a run that ended is
// found, with the run's end, until it is ended itself; one of an open
// run, or of another kind, is not.
func abandonedSteps(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	open, _ := asking(t, s, w, "member:1")
	ended, st := asking(t, s, w, "member:2")
	canceled := ended
	canceled.State, canceled.EndedAt, canceled.UpdatedAt = workflows.RunCanceled, runAt.Add(time.Minute), runAt.Add(time.Minute)
	if err := s.MoveRun(t.Context(), canceled, ended, nil, workflows.RunEventOf(canceled)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AbandonedSteps(t.Context(), "wait", uuid.UUID{}, 10); err != nil || len(got) != 0 {
		t.Errorf("another kind: %+v, %v", got, err)
	}
	got, err := s.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 10)
	want := workflows.Abandoned{RunID: ended.ID, WorkflowID: w.ID, RunState: workflows.RunCanceled, Step: st}
	if err != nil || len(got) != 1 || !sameAbandoned(got[0], want) {
		t.Fatalf("abandoned %+v, %v; want the canceled run's step, not the open run %v's", got, err, open.ID)
	}
	settleOnce(t, s, got[0])
	if got, err := s.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 10); err != nil || len(got) != 0 {
		t.Errorf("after its end: %+v, %v", got, err)
	}
	steps, err := s.RunSteps(t.Context(), ended.ID)
	if err != nil || len(steps) != 1 || steps[0].State != workflows.StepSkipped || !steps[0].EndedAt.Equal(runAt.Add(time.Minute)) {
		t.Errorf("steps %+v, %v", steps, err)
	}
}

// settleOnce ends ab's step: not with an effect other than its own, not
// when the cancel fails, then once, with one cancel.
func settleOnce(t *testing.T, s workflows.Store, ab workflows.Abandoned) {
	t.Helper()
	end := ab.Step
	end.State, end.EndedAt = workflows.StepSkipped, runAt.Add(time.Minute)
	stale := ab
	stale.Step.EffectID = uuid.NewV7()
	cancels := 0
	cancel := func(context.Context) error { cancels++; return nil }
	if ok, err := s.SettleAbandoned(t.Context(), stale, end, cancel); err != nil || ok || cancels != 0 {
		t.Errorf("another effect: %v, %v, %d cancels; want none", ok, err, cancels)
	}
	failing := errors.New("chat is down")
	if _, err := s.SettleAbandoned(t.Context(), ab, end, func(context.Context) error { return failing }); !errors.Is(err, failing) {
		t.Errorf("a failing cancel: %v", err)
	}
	if got, err := s.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 10); err != nil || len(got) != 1 {
		t.Errorf("after a failing cancel: %+v, %v; want the step still running", got, err)
	}
	for i, want := range []bool{true, false} {
		if ok, err := s.SettleAbandoned(t.Context(), ab, end, cancel); err != nil || ok != want || cancels != 1 {
			t.Errorf("settle %d: %v, %v, %d cancels; want %v and one cancel", i, ok, err, cancels, want)
		}
	}
}

// retriedBetween: a run retried after the sweep found its step keeps the
// step and its answer, which the retry goes on waiting for.
func retriedBetween(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	r, st := asking(t, s, w, "member:1")
	failed := r
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt, runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	found, err := s.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 10)
	if err != nil || len(found) != 1 {
		t.Fatalf("abandoned %+v, %v", found, err)
	}
	next := failed
	next.Error, next.EndedAt, next.UpdatedAt = "", time.Time{}, runAt.Add(time.Minute)
	if _, err := s.RetryRun(t.Context(), next, failed, workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
		t.Fatal(err)
	}
	end := found[0].Step
	end.State, end.Error, end.EndedAt = workflows.StepFailed, failed.Error, runAt.Add(2*time.Minute)
	ok, err := s.SettleAbandoned(t.Context(), found[0], end, func(context.Context) error {
		t.Error("the retried run's answer was canceled")
		return nil
	})
	if err != nil || ok {
		t.Errorf("settled %v, %v; want nothing", ok, err)
	}
	steps, err := s.RunSteps(t.Context(), r.ID)
	if err != nil || len(steps) != 1 || steps[0].State != workflows.StepRunning || steps[0].EffectID != st.EffectID {
		t.Errorf("steps %+v, %v; want the step running with its effect", steps, err)
	}
}

// sameAbandoned compares what the stores give of an abandoned step.
func sameAbandoned(a, b workflows.Abandoned) bool {
	return a.RunID == b.RunID && a.WorkflowID == b.WorkflowID && a.RunState == b.RunState && a.RunError == b.RunError &&
		a.Step.EffectID == b.Step.EffectID && a.Step.Path == b.Step.Path && a.Step.Kind == b.Step.Kind
}
