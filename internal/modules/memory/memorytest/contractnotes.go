// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

func notesKept(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada, bob, helper, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	note := func(user, assistant uuid.UUID) memory.Note {
		return memory.Note{ID: uuid.NewV7(), UserID: user, AssistantID: assistant, Text: "Be brief", CreatedAt: day, UpdatedAt: day}
	}
	first, second, forOther, bobs := note(ada, helper), note(ada, helper), note(ada, other), note(bob, helper)
	for _, n := range []memory.Note{second, bobs, forOther, first} {
		if err := s.InsertNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertNote(ctx, first); err == nil {
		t.Error("a second note of one id was stored")
	}
	if got, err := s.Note(ctx, ada, first.ID); err != nil || got.Text != first.Text || got.AssistantID != helper || !got.CreatedAt.Equal(day) {
		t.Errorf("ada's note: %+v, %v", got, err)
	}
	if _, err := s.Note(ctx, bob, first.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("ada's note as bob: %v", err)
	}
	change := first
	change.AssistantID, change.CreatedAt, change.Text, change.UpdatedAt = other, day.Add(time.Hour), "Be thorough", day.Add(time.Hour)
	if err := s.UpdateNote(ctx, change); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Note(ctx, ada, first.ID)
	if got.Text != "Be thorough" || !got.UpdatedAt.Equal(change.UpdatedAt) || got.AssistantID != helper || !got.CreatedAt.Equal(day) {
		t.Errorf("after the change, the text and its time only: %+v", got)
	}
	change.UserID = bob
	if err := s.UpdateNote(ctx, change); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("ada's note changed as bob: %v", err)
	}
	if got, err := s.NotesOf(ctx, ada, helper); err != nil || len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Errorf("ada's notes for the helper, oldest first: %+v, %v", got, err)
	}
	if err := s.DeleteNote(ctx, bob, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Note(ctx, ada, first.ID); err != nil {
		t.Errorf("bob deleted ada's note: %v", err)
	}
	if err := s.DeleteNote(ctx, ada, first.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NotesOf(ctx, ada, helper); len(got) != 1 || got[0].ID != second.ID {
		t.Errorf("ada's notes after the deletion: %+v", got)
	}
}
