// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// personErased: a person's export holds their notes and the entries that
// name them; their erasure takes the notes and their name.
func personErased(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	owned, proposed, requested, confirmedBy, others := actionItem(uuid.NewV7(), ada, day), newEntry(uuid.NewV7(), day),
		newEntry(uuid.NewV7(), day), confirmed(newEntry(uuid.NewV7(), day)), actionItem(uuid.NewV7(), bob, day)
	proposed.ProposedBy, requested.RequestedBy, confirmedBy.ConfirmedBy = ada, ada, ada
	insert(t, s, others, confirmedBy, requested, proposed, owned)
	note := memory.Note{ID: uuid.NewV7(), UserID: ada, AssistantID: uuid.NewV7(), Text: "Be brief", CreatedAt: day, UpdatedAt: day}
	bobs := note
	bobs.ID, bobs.UserID = uuid.NewV7(), bob
	for _, n := range []memory.Note{note, bobs} {
		if err := s.InsertNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	data, err := s.PersonalData(ctx, ada)
	if err != nil || len(data.Notes) != 1 || data.Notes[0].ID != note.ID || !slices.Equal(ids(data.Entries), sortedIDs(owned, proposed, requested, confirmedBy)) {
		t.Errorf("ada's data, entries by id: %+v, %v", data, err)
	}
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if data, _ := s.PersonalData(ctx, ada); len(data.Notes) != 0 || len(data.Entries) != 0 {
		t.Errorf("ada's data after her erasure: %+v", data)
	}
	got, _ := s.Entry(ctx, owned.ID)
	if got.OwnerID != (uuid.UUID{}) || got.ReminderID != (uuid.UUID{}) || !got.DueAt.Equal(owned.DueAt) || got.Text != owned.Text {
		t.Errorf("her action item, without its owner and reminder: %+v", got)
	}
	if got, _ := s.Entry(ctx, others.ID); got.OwnerID != bob || got.ReminderID != others.ReminderID {
		t.Errorf("bob's action item: %+v", got)
	}
	if data, _ := s.PersonalData(ctx, bob); len(data.Notes) != 1 || len(data.Entries) != 1 {
		t.Errorf("bob's data after ada's erasure: %+v", data)
	}
}
