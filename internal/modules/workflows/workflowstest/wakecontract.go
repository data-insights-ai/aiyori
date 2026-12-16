// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// wakingSteps: what a step posted wakes its run. A waiting run at that
// step runs again with its job; a running one moves on in time, so the
// job at work on it finds its move refused.
func wakingSteps(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, effect := claimedRun(t, s, w, "member:1")
	waiting := r
	waiting.State, waiting.WaitUntil, waiting.UpdatedAt = workflows.RunWaiting, runAt.Add(time.Hour), runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), waiting, r, nil, workflows.RunEventOf(waiting)); err != nil {
		t.Fatal(err)
	}
	if at, err := s.RunAtStep(t.Context(), effect); err != nil || at.ID != r.ID {
		t.Errorf("the run at the waiting step: %+v, %v", at, err)
	}
	enqueued()
	woke, err := s.WakeStep(t.Context(), effect, runAt.Add(time.Minute))
	got, rerr := s.Run(t.Context(), r.ID)
	if err != nil || rerr != nil || !woke || got.State != workflows.RunRunning || !got.WaitUntil.IsZero() {
		t.Fatalf("the waiting run: %v, %+v, %v %v", woke, got, err, rerr)
	}
	if ids := enqueued(); !slices.Equal(ids, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v; want the woken run", ids)
	}
	if at, err := s.RunAtStep(t.Context(), effect); err != nil || at.ID != r.ID {
		t.Errorf("the run at the running step: %+v, %v", at, err)
	}
	// Running: woken again at the same moment, it still moves on in time,
	// so a move from what the job read is refused.
	if woke, err := s.WakeStep(t.Context(), effect, got.UpdatedAt); err != nil || !woke {
		t.Fatalf("the running run: %v, %v", woke, err)
	}
	moved := got
	moved.State, moved.WaitUntil = workflows.RunWaiting, runAt.Add(time.Hour)
	if err := s.MoveRun(t.Context(), moved, got, nil, workflows.RunEventOf(moved)); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a move from before the wake: %v; want a conflict", err)
	}
}

// wakingNothing: a run at another step, an ended one, one past its
// deadline and an unknown effect wake nothing, and RunAtStep finds no
// such run but the one past its deadline, which the round ends.
func wakingNothing(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	if woke, err := s.WakeStep(t.Context(), uuid.NewV7(), runAt.Add(time.Minute)); err != nil || woke {
		t.Errorf("an unknown effect woke %v, %v", woke, err)
	}
	onward, onwardEffect := claimedRun(t, s, w, "member:3")
	next := onward
	next.Position, next.UpdatedAt = "/steps/1", runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), next, onward, nil, workflows.RunEventOf(next)); err != nil {
		t.Fatal(err)
	}
	if woke, err := s.WakeStep(t.Context(), onwardEffect, runAt.Add(time.Minute)); err != nil || woke {
		t.Errorf("a run at another step woke %v, %v", woke, err)
	}
	if _, err := s.RunAtStep(t.Context(), onwardEffect); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a run at another step: %v; want ErrNotFound", err)
	}
	late, lateEffect := claimedRun(t, s, w, "member:2")
	if woke, err := s.WakeStep(t.Context(), lateEffect, late.Deadline); err != nil || woke {
		t.Errorf("a run past its deadline woke %v, %v", woke, err)
	}
	ended := late
	ended.State, ended.Position, ended.EndedAt, ended.UpdatedAt = workflows.RunSucceeded, "", runAt.Add(time.Minute), runAt.Add(time.Minute)
	step := workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "wait", State: workflows.StepSucceeded, EffectID: lateEffect, StartedAt: runAt, EndedAt: runAt.Add(time.Minute),
	}
	if err := s.MoveRun(t.Context(), ended, late, []workflows.StepRun{step}, workflows.RunEventOf(ended)); err != nil {
		t.Fatal(err)
	}
	if woke, err := s.WakeStep(t.Context(), lateEffect, runAt.Add(2*time.Minute)); err != nil || woke {
		t.Errorf("an ended run woke %v, %v", woke, err)
	}
	if _, err := s.RunAtStep(t.Context(), lateEffect); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("an ended run: %v; want ErrNotFound", err)
	}
}

// claimedRun starts a run of w whose first step is claimed, and returns
// it with the step's effect id.
func claimedRun(t *testing.T, s workflows.Store, w workflows.Workflow, key string) (workflows.Run, uuid.UUID) {
	t.Helper()
	r, _, err := s.InsertRun(t.Context(), newRun(w, key, runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimStep(t.Context(), r.ID, workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "wait", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, claim.EffectID
}
