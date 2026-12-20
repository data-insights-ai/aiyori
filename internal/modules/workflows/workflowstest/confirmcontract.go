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
	if _, err := s.ErasePerson(t.Context(), writer, at); err != nil {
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
	if _, err := s.ErasePerson(t.Context(), owner, at); err != nil {
		t.Fatal(err)
	}
	by, err := s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || !slices.Equal(by, []uuid.UUID{admin}) {
		t.Errorf("after the owner's erasure %v, %v", by, err)
	}
	if err := s.Delete(t.Context(), w.ID, workflows.Event{}); err != nil {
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
