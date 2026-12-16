// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// asking starts a run of w whose first step, an assistant step, asks and
// waits.
func asking(t *testing.T, s workflows.Store, w workflows.Workflow, key string) (workflows.Run, workflows.StepRun) {
	t.Helper()
	r, _, err := s.InsertRun(t.Context(), newRun(w, key, runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	st := workflows.StepRun{Path: "/steps/0", StepID: "a", Kind: "assistant", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt}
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
	if got, err := s.AbandonedSteps(t.Context(), "wait", 10); err != nil || len(got) != 0 {
		t.Errorf("another kind: %+v, %v", got, err)
	}
	got, err := s.AbandonedSteps(t.Context(), "assistant", 10)
	want := workflows.Abandoned{RunID: ended.ID, WorkflowID: w.ID, RunState: workflows.RunCanceled, Step: st}
	if err != nil || len(got) != 1 || !sameAbandoned(got[0], want) {
		t.Fatalf("abandoned %+v, %v; want the canceled run's step, not the open run %v's", got, err, open.ID)
	}
	st.State, st.EndedAt = workflows.StepSkipped, runAt.Add(time.Minute)
	if err := s.EndStep(t.Context(), ended.ID, st); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AbandonedSteps(t.Context(), "assistant", 10); err != nil || len(got) != 0 {
		t.Errorf("after its end: %+v, %v", got, err)
	}
	steps, err := s.RunSteps(t.Context(), ended.ID)
	if err != nil || len(steps) != 1 || steps[0].State != workflows.StepSkipped || !steps[0].EndedAt.Equal(st.EndedAt) {
		t.Errorf("steps %+v, %v", steps, err)
	}
}

// sameAbandoned compares what the stores give of an abandoned step.
func sameAbandoned(a, b workflows.Abandoned) bool {
	return a.RunID == b.RunID && a.WorkflowID == b.WorkflowID && a.RunState == b.RunState && a.RunError == b.RunError &&
		a.Step.EffectID == b.Step.EffectID && a.Step.Path == b.Step.Path && a.Step.Kind == b.Step.Kind
}
