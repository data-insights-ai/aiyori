// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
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
	insertNotes(t, s, note, bobs)
	data, err := s.PersonalData(ctx, ada)
	if err != nil || len(data.Notes) != 1 || data.Notes[0].ID != note.ID || !slices.Equal(ids(data.Entries), sortedIDs(owned, proposed, requested, confirmedBy)) {
		t.Errorf("ada's data, entries by id: %+v, %v", data, err)
	}
	eraseUnheld(t, s, ada, owned, proposed, requested, confirmedBy)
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

func insertNotes(t *testing.T, s memory.Store, notes ...memory.Note) {
	t.Helper()
	for _, n := range notes {
		if err := s.InsertNote(t.Context(), n); err != nil {
			t.Fatal(err)
		}
	}
}

// eraseUnheld erases person with no hold in force, after it checked that
// the messages chat is asked about are those of the entries naming them.
func eraseUnheld(t *testing.T, s memory.Store, person uuid.UUID, naming ...memory.Entry) {
	t.Helper()
	ctx := t.Context()
	messages, err := s.NamingMessages(ctx, []uuid.UUID{person})
	want := make([]uuid.UUID, len(naming))
	for i, e := range naming {
		want[i] = e.MessageID
	}
	slices.SortFunc(want, uuid.UUID.Compare)
	slices.SortFunc(messages, uuid.UUID.Compare)
	if err != nil || !slices.Equal(messages, want) {
		t.Errorf("the messages of the entries naming them: %v, %v", messages, err)
	}
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		kept, err := tx.ErasePerson(ctx, person, memory.HeldCheck{Checked: messages, Keep: []uuid.UUID{}})
		if err == nil && kept != 0 {
			t.Errorf("kept %d entries without a hold", kept)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// heldNamesKept: an erasure leaves the person's names on the entries of a
// message a hold keeps and of one it did not check, clears a held action
// item's reminder all the same, and counts the entries that still name
// them.
func heldNamesKept(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada := uuid.NewV7()
	held, unchecked, free := actionItem(uuid.NewV7(), ada, day), newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day)
	held.ConfirmedBy, unchecked.ProposedBy, free.ProposedBy = ada, ada, ada
	insert(t, s, held, unchecked, free)

	err := s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		kept, err := tx.ErasePerson(ctx, ada, memory.HeldCheck{Checked: []uuid.UUID{held.MessageID, free.MessageID}, Keep: []uuid.UUID{held.MessageID}})
		if err == nil && kept != 2 {
			t.Errorf("kept %d entries naming ada, want the held and the unchecked", kept)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Entry(ctx, held.ID)
	if err != nil || got.OwnerID != ada || got.ConfirmedBy != ada || got.ReminderID != (uuid.UUID{}) {
		t.Errorf("the held action item: %+v, %v", got, err)
	}
	got, err = s.Entry(ctx, unchecked.ID)
	if err != nil || got.ProposedBy != ada {
		t.Errorf("the unchecked entry: %+v, %v", got, err)
	}
	got, err = s.Entry(ctx, free.ID)
	if err != nil || got.ProposedBy != (uuid.UUID{}) {
		t.Errorf("the entry no hold keeps: %+v, %v", got, err)
	}
	_, err = s.ErasePerson(ctx, ada, memory.HeldCheck{})
	if err == nil {
		t.Error("an erasure outside a transaction")
	}
}

// namedPeople: the accounts entries name in any role, by id after a
// cursor, none twice.
func namedPeople(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada := uuid.NewV7()
	owned, proposed := actionItem(uuid.NewV7(), ada, day), newEntry(uuid.NewV7(), day)
	proposed.ProposedBy = ada
	insert(t, s, owned, proposed)
	want := []uuid.UUID{ada, owned.ProposedBy, owned.ConfirmedBy}
	slices.SortFunc(want, uuid.UUID.Compare)
	got, err := s.NamedPeople(ctx, uuid.UUID{}, 10)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("named %v, %v; want %v", got, err, want)
	}
	got, err = s.NamedPeople(ctx, want[0], 1)
	if err != nil || !slices.Equal(got, want[1:2]) {
		t.Errorf("one after the first %v, %v", got, err)
	}
}

// erasedForgotten: the sweep's ForgetErased clears the names of several
// erased people at once, in a transaction only, but on the entries of a
// message held keeps or did not check, and leaves their notes and others'
// names alone.
func erasedForgotten(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada, bob, cy := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	adas, bobs, held, unchecked, cys := newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day),
		newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day)
	adas.ProposedBy, bobs.RequestedBy, held.ProposedBy, unchecked.ProposedBy, cys.ProposedBy = ada, bob, ada, bob, cy
	insert(t, s, adas, bobs, held, unchecked, cys)
	note := memory.Note{ID: uuid.NewV7(), UserID: ada, AssistantID: uuid.NewV7(), Text: "Be brief", CreatedAt: day, UpdatedAt: day}
	insertNotes(t, s, note)
	check := memory.HeldCheck{Checked: []uuid.UUID{adas.MessageID, bobs.MessageID, held.MessageID}, Keep: []uuid.UUID{held.MessageID}}

	err := s.ForgetErased(ctx, []uuid.UUID{ada, bob}, check)
	if err == nil {
		t.Error("ForgetErased outside a transaction")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		return tx.ForgetErased(ctx, []uuid.UUID{ada, bob}, check)
	})
	if err != nil {
		t.Fatal(err)
	}
	for e, want := range map[uuid.UUID]uuid.UUID{adas.ID: {}, held.ID: ada, unchecked.ID: bob, cys.ID: cy} {
		got, err := s.Entry(ctx, e)
		if err != nil || got.ProposedBy != want {
			t.Errorf("entry %v proposed by %v, %v; want %v", e, got.ProposedBy, err, want)
		}
	}
	got, err := s.Entry(ctx, bobs.ID)
	if err != nil || got.RequestedBy != (uuid.UUID{}) {
		t.Errorf("bob's request after the sweep: %+v, %v", got, err)
	}
	data, err := s.PersonalData(ctx, ada)
	if err != nil || len(data.Notes) != 1 {
		t.Errorf("ada's notes after the sweep %+v, %v", data.Notes, err)
	}
}
