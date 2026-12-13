// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notes_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// A person keeps notes for their own assistant; nobody else sees or
// changes them, and only that person's own runs read them.
func TestNotesAreTheirPersonsOwn(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	_, mineID := h.Assistant(adaID)

	n, err := h.Notes.AddNote(ada, mineID, "  I prefer short answers in German.  ")
	if err != nil || n.Text != "I prefer short answers in German." {
		t.Fatalf("add = %+v, %v", n, err)
	}
	if _, err := h.Notes.Notes(bob, mineID); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("Bob lists Ada's notes: %v", err)
	}
	if _, err := h.Notes.UpdateNote(bob, n.ID, "x"); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("Bob edits Ada's note: %v", err)
	}
	if _, err := h.Notes.AddNote(bob, mineID, "x"); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("Bob notes for Ada's assistant: %v", err)
	}
	limited := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, KeyID: uuid.NewV7(), Channels: []uuid.UUID{}})
	if _, err := h.Notes.Notes(limited, mineID); !errors.Is(err, memory.ErrForbidden) {
		t.Fatalf("a key limited to channels lists notes: %v", err)
	}
	if _, err := h.Notes.UpdateNote(ada, n.ID, "Short answers, please."); err != nil {
		t.Fatal(err)
	}
	if read, _ := h.Service.NotesFor(t.Context(), mineID, adaID); len(read) != 1 || read[0].Text != "Short answers, please." {
		t.Fatalf("the owner's run reads %+v", read)
	}
	if read, _ := h.Service.NotesFor(t.Context(), mineID, bobID); len(read) != 0 {
		t.Fatalf("someone else's run reads %+v", read)
	}
	if err := h.Notes.DeleteNote(ada, n.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := h.Notes.Notes(ada, mineID); len(left) != 0 {
		t.Fatalf("left = %+v", left)
	}
	if got := len(h.Store.Events()); got != 3 || h.Store.Events()[0].Type != memory.NotesChanged {
		t.Errorf("events = %+v", h.Store.Events())
	}
}
