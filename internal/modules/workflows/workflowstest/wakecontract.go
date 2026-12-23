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

const parallelDef = `{"trigger":{"kind":"member"},"steps":[{"id":"p","kind":"parallel","branches":[` +
	`{"steps":[{"id":"a","kind":"wait","minutes":1}]},{"steps":[{"id":"b","kind":"wait","minutes":1}]}]}]}`

// branchSteps: a step in an open branch of a parallel step is claimed,
// and what it posted wakes its run and finds it, as the run's own
// position does; once its branch ended, it is none of these.
func branchSteps(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, parallelDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	const branch, at = "/steps/0/branches/0", "/steps/0/branches/0/steps/0"
	started := r
	started.Data = map[string]string{"trigger.member": "x", workflows.BranchKey(branch): at}
	started.UpdatedAt = runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), started, r, nil, workflows.RunEventOf(started)); err != nil {
		t.Fatal(err)
	}
	step := workflows.StepRun{Path: at, StepID: "a", Kind: "wait", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt}
	claimed, err := s.ClaimStep(t.Context(), r.ID, step)
	if err != nil || claimed.EffectID != step.EffectID {
		t.Fatalf("the claim of the branch's step: %+v, %v", claimed, err)
	}
	waiting := started
	waiting.State, waiting.WaitUntil, waiting.UpdatedAt = workflows.RunWaiting, runAt.Add(time.Hour), runAt.Add(2*time.Second)
	if err := s.MoveRun(t.Context(), waiting, started, nil, workflows.RunEventOf(waiting)); err != nil {
		t.Fatal(err)
	}
	if found, err := s.RunAtStep(t.Context(), step.EffectID); err != nil || found.ID != r.ID {
		t.Errorf("the run at the branch's step: %+v, %v", found, err)
	}
	enqueued()
	woke, err := s.WakeStep(t.Context(), step.EffectID, runAt.Add(time.Minute))
	if err != nil || !woke {
		t.Fatalf("the branch's step woke %v, %v", woke, err)
	}
	if ids := enqueued(); !slices.Equal(ids, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v; want the woken run", ids)
	}
	running, err := s.Run(t.Context(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	endedBranch(t, s, running, step, branch)
}

// endedBranch ends the branch of step: its effect then wakes and finds
// nothing, and a claim in a branch the run is not in is refused.
func endedBranch(t *testing.T, s workflows.Store, running workflows.Run, step workflows.StepRun, branch string) {
	r := running
	done := step
	done.State, done.EndedAt = workflows.StepSucceeded, runAt.Add(2*time.Minute)
	ended := running
	ended.Data = map[string]string{"trigger.member": "x", workflows.BranchKey(branch): workflows.BranchEnded}
	ended.UpdatedAt = runAt.Add(2 * time.Minute)
	if err := s.MoveRun(t.Context(), ended, running, []workflows.StepRun{done}, workflows.RunEventOf(ended)); err != nil {
		t.Fatal(err)
	}
	if woke, err := s.WakeStep(t.Context(), step.EffectID, runAt.Add(3*time.Minute)); err != nil || woke {
		t.Errorf("an ended branch's step woke %v, %v", woke, err)
	}
	if _, err := s.RunAtStep(t.Context(), step.EffectID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the run at an ended branch's step: %v; want ErrNotFound", err)
	}
	again := workflows.StepRun{
		Path: "/steps/0/branches/1/steps/0", StepID: "b", Kind: "wait", State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: runAt,
	}
	if _, err := s.ClaimStep(t.Context(), r.ID, again); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a claim in a branch the run is not in: %v; want a conflict", err)
	}
}

// heldRun inserts a held run: no job is queued for it, the move of the
// request that holds it queues one, and the run is stored as any.
func heldRun(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	run := newRun(w, "webhook:1", runAt)
	run.Held, run.Trigger = true, "webhook" // a webhook's run, which the check once refused
	r, added, err := s.InsertRun(t.Context(), run, workflows.RunLimits{PerHour: 3, AtOnce: 2})
	if err != nil || !added || r.State != workflows.RunRunning {
		t.Fatalf("held: %+v %v %v", r, added, err)
	}
	if got := enqueued(); len(got) != 0 {
		t.Errorf("enqueued %v; want none for a held run", got)
	}
	stored, err := s.Run(t.Context(), r.ID)
	if err != nil || stored.Held {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	next := stored
	next.Position, next.UpdatedAt = "/steps/1", runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), next, stored, nil, workflows.RunEventOf(next)); err != nil {
		t.Fatal(err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v after the move; want the run", got)
	}
}

func waking(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	waiting := r
	waiting.State, waiting.WaitUntil = workflows.RunWaiting, runAt.Add(time.Hour)
	if err := s.MoveRun(t.Context(), waiting, r, nil, workflows.RunEventOf(waiting)); err != nil {
		t.Fatal(err)
	}
	enqueued()
	if n, err := s.WakeRuns(t.Context(), runAt.Add(time.Minute), 10); err != nil || n != 0 {
		t.Errorf("before its time: %d %v", n, err)
	}
	if n, err := s.WakeRuns(t.Context(), runAt.Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("at its time: %d %v", n, err)
	}
	got, err := s.Run(t.Context(), r.ID)
	if err != nil || got.State != workflows.RunRunning || !got.WaitUntil.IsZero() {
		t.Errorf("woken: %+v %v", got, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{r.ID}) {
		t.Errorf("enqueued %v", got)
	}
}

// superseded: a new version ends what an older one waited for: its
// request goes, and its waiting run is woken with a job, to end.
func superseded(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	person := uuid.NewV7()
	waiting := r
	waiting.State, waiting.WaitUntil, waiting.UpdatedAt = workflows.RunWaiting, r.Deadline, runAt.Add(time.Second)
	ev := workflows.RunEventOf(waiting)
	ev.Unconfirmed = workflows.UnconfirmedOf(w, person, w.Version, runAt)
	if err := s.MoveRun(t.Context(), waiting, r, nil, ev); err != nil {
		t.Fatal(err)
	}
	enqueued()
	next := w
	next.Version, next.UpdatedAt = w.Version+1, runAt.Add(time.Minute)
	if err := s.Update(t.Context(), next, w, true, w.OwnerID, workflows.Event{WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := s.UnconfirmedOf(t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(list) != 0 {
		t.Errorf("still waits %+v, %v", list, err)
	}
	woken, err := s.Run(t.Context(), r.ID)
	if err != nil || woken.State != workflows.RunRunning || !slices.Contains(enqueued(), r.ID) {
		t.Errorf("the run is %s, %v; want it woken with a job", woken.State, err)
	}
}
