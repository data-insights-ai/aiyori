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

// confirmed: a version's confirmation is kept once per person, goes with
// the person's erasure and the workflow's deletion, and a message no
// post step posted names no step.
func confirmed(t *testing.T, s workflows.Store, newWorkflow maker) {
	owner, admin := uuid.NewV7(), uuid.NewV7()
	w := newWorkflow(uuid.NewV7(), owner, "Calls")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, by := range []uuid.UUID{owner, owner, admin} {
		if err := s.Confirm(t.Context(), w.ID, 1, by, at); err != nil {
			t.Fatal(err)
		}
	}
	by, err := s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || len(by) != 2 || !slices.Contains(by, owner) || !slices.Contains(by, admin) {
		t.Errorf("version 1 confirmed by %v, %v", by, err)
	}
	by, err = s.ConfirmedBy(t.Context(), w.ID, 2)
	if err != nil || len(by) != 0 {
		t.Errorf("version 2 confirmed by %v, %v", by, err)
	}
	enabled(t, s, w, owner, admin, at)
	unconfirmed(t, s, w, owner, admin, at)
}

// enabled: a version keeps who wrote or enabled it, stored with the save
// alone: a save that fails records nobody. Erasing them takes it.
func enabled(t *testing.T, s workflows.Store, w workflows.Workflow, owner, _ uuid.UUID, at time.Time) {
	got, err := s.EnablerOf(t.Context(), w.ID, 1)
	if err != nil || got != owner {
		t.Errorf("version 1 enabled by %v, %v", got, err)
	}
	writer := uuid.NewV7()
	next := w
	next.Version, next.UpdatedAt = 2, at
	stale := w
	stale.Enabled = !w.Enabled
	err = s.Update(t.Context(), next, stale, true, writer, workflows.Event{WorkflowID: w.ID, Enables: true})
	if !errors.Is(err, workflows.ErrStale) {
		t.Fatalf("a stale save: %v", err)
	}
	_, err = s.EnablerOf(t.Context(), w.ID, 2)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a failed save recorded an enabler: %v", err)
	}
	if err := s.Update(t.Context(), next, w, true, writer, workflows.Event{WorkflowID: w.ID, Enables: true}); err != nil {
		t.Fatal(err)
	}
	got, err = s.EnablerOf(t.Context(), w.ID, 2)
	if err != nil || got != writer {
		t.Errorf("version 2 enabled by %v, %v", got, err)
	}
	if _, _, err := s.ErasePerson(t.Context(), writer, at, NoHolds); err != nil {
		t.Fatal(err)
	}
	_, err = s.EnablerOf(t.Context(), w.ID, 2)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("an erased writer still enabled version 2: %v", err)
	}
}

// unconfirmed: erasing a person takes their confirmations, deleting the
// workflow all of them.
func unconfirmed(t *testing.T, s workflows.Store, w workflows.Workflow, owner, admin uuid.UUID, at time.Time) {
	if _, _, err := s.ErasePerson(t.Context(), owner, at, NoHolds); err != nil {
		t.Fatal(err)
	}
	by, err := s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || !slices.Equal(by, []uuid.UUID{admin}) {
		t.Errorf("after the owner's erasure %v, %v", by, err)
	}
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	by, err = s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || len(by) != 0 {
		t.Errorf("after the deletion %v, %v", by, err)
	}
	_, err = s.PostOf(t.Context(), uuid.NewV7())
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a message no step posted: %v", err)
	}
}

// waitsToConfirm: a move keeps the version its calls wait for once per
// person, listed while a run of it is open; the confirmation takes it,
// as do erasing the person and deleting the workflow.
func waitsToConfirm(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	person := uuid.NewV7()
	wait := func(from workflows.Run, at time.Time) workflows.Run {
		t.Helper()
		next := from
		next.State, next.WaitUntil, next.UpdatedAt = workflows.RunWaiting, r.Deadline, at
		ev := workflows.RunEventOf(next)
		ev.Unconfirmed = workflows.UnconfirmedOf(w, person, w.Version, at)
		if err := s.MoveRun(t.Context(), next, from, nil, ev); err != nil {
			t.Fatal(err)
		}
		return next
	}
	wait(wait(r, runAt.Add(time.Second)), runAt.Add(2*time.Second))
	list, err := s.UnconfirmedOf(t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].WorkflowID != w.ID || list[0].Version != w.Version || list[0].ChannelID != w.ChannelID ||
		!list[0].CreatedAt.Equal(runAt.Add(time.Second)) {
		t.Fatalf("waits %+v, %v", list, err)
	}
	if got, err := s.UnconfirmedOne(t.Context(), person, list[0].ID); err != nil || got.ID != list[0].ID {
		t.Errorf("one %+v, %v", got, err)
	}
	if others, err := s.UnconfirmedOf(t.Context(), uuid.NewV7(), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(others) != 0 {
		t.Errorf("another's %+v, %v", others, err)
	}
	if other, err := s.UnconfirmedOf(t.Context(), person, uuid.NewV7(), time.Time{}, uuid.UUID{}, 10); err != nil || len(other) != 0 {
		t.Errorf("in another channel %+v, %v", other, err)
	}
	confirmedThenErased(t, s, w, r, person, list[0].ID, wait)
}

// confirmedThenErased: the confirmation takes the wait, so do erasing the
// person and the end of the run.
func confirmedThenErased(
	t *testing.T, s workflows.Store, w workflows.Workflow, r workflows.Run, person, id uuid.UUID,
	wait func(workflows.Run, time.Time) workflows.Run,
) {
	if err := s.Confirm(t.Context(), w.ID, w.Version, person, runAt.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the confirmation: %v", err)
	}
	woken, err := s.Run(t.Context(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	waiting := wait(woken, runAt.Add(time.Minute))
	if _, _, err := s.ErasePerson(t.Context(), person, runAt.Add(time.Minute), NoHolds); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the erasure: %v", err)
	}
	again := wait(waiting, runAt.Add(2*time.Minute))
	if _, err := s.UnconfirmedOne(t.Context(), person, id); err != nil {
		t.Errorf("waiting again: %v", err)
	}
	ended := again
	ended.State, ended.EndedAt, ended.UpdatedAt = workflows.RunFailed, runAt.Add(3*time.Minute), runAt.Add(3*time.Minute)
	if err := s.MoveRun(t.Context(), ended, again, nil, workflows.RunEventOf(ended)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("with its run ended: %v", err)
	}
}
