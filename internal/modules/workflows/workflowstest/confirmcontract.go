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

// enabled: a version keeps who last wrote or enabled it, which erasing
// them takes.
func enabled(t *testing.T, s workflows.Store, w workflows.Workflow, owner, admin uuid.UUID, at time.Time) {
	_, err := s.EnablerOf(t.Context(), w.ID, 1)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("nobody enabled it yet: %v", err)
	}
	for _, by := range []uuid.UUID{admin, owner} {
		if err := s.SetEnabler(t.Context(), w.ID, 1, by, at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.EnablerOf(t.Context(), w.ID, 1)
	if err != nil || got != owner {
		t.Errorf("enabled by %v, %v", got, err)
	}
	former := uuid.NewV7()
	if err := s.SetEnabler(t.Context(), w.ID, 2, former, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ErasePerson(t.Context(), former, at); err != nil {
		t.Fatal(err)
	}
	_, err = s.EnablerOf(t.Context(), w.ID, 2)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("an erased admin still enabled version 2: %v", err)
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
