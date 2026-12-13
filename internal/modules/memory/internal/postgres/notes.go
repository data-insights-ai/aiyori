// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// InsertNote implements memory.Store.
func (s *Store) InsertNote(ctx context.Context, n memory.Note) error {
	return s.q(ctx).InsertNote(ctx, gen.InsertNoteParams{
		ID: n.ID, UserID: n.UserID, AssistantID: n.AssistantID, Text: n.Text, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	})
}

// Note implements memory.Store.
func (s *Store) Note(ctx context.Context, userID, id uuid.UUID) (memory.Note, error) {
	row, err := s.q(ctx).Note(ctx, gen.NoteParams{UserID: userID, ID: id})
	return noteOf(row), mapErr(err)
}

// UpdateNote implements memory.Store.
func (s *Store) UpdateNote(ctx context.Context, n memory.Note) error {
	return one(s.q(ctx).UpdateNote(ctx, gen.UpdateNoteParams{UserID: n.UserID, ID: n.ID, Text: n.Text, UpdatedAt: n.UpdatedAt}))
}

// DeleteNote implements memory.Store.
func (s *Store) DeleteNote(ctx context.Context, userID, id uuid.UUID) error {
	return s.q(ctx).DeleteNote(ctx, gen.DeleteNoteParams{UserID: userID, ID: id})
}

// NotesOf implements memory.Store.
func (s *Store) NotesOf(ctx context.Context, userID, assistantID uuid.UUID) ([]memory.Note, error) {
	rows, err := s.q(ctx).NotesOf(ctx, gen.NotesOfParams{UserID: userID, AssistantID: assistantID})
	return notesOf(rows), err
}

// PersonalData implements memory.Store.
func (s *Store) PersonalData(ctx context.Context, userID uuid.UUID) (memory.PersonalData, error) {
	notes, err := s.q(ctx).AllNotesOf(ctx, userID)
	if err != nil {
		return memory.PersonalData{}, err
	}
	entries, err := s.q(ctx).EntriesOfPerson(ctx, userID)
	if err != nil {
		return memory.PersonalData{}, err
	}
	return memory.PersonalData{Notes: notesOf(notes), Entries: entriesOf(entries)}, nil
}

// ErasePerson implements memory.Store, in one transaction.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		q := s.q(ctx)
		for _, step := range []func(context.Context, uuid.UUID) error{q.EraseNotes, q.ForgetOwner, q.ForgetProposer, q.ForgetRequester, q.ForgetConfirmer} {
			if err := step(ctx, userID); err != nil {
				return err
			}
		}
		return nil
	})
}

func notesOf(rows []gen.MemoryNote) []memory.Note {
	out := make([]memory.Note, len(rows))
	for i, r := range rows {
		out[i] = noteOf(r)
	}
	return out
}

func noteOf(r gen.MemoryNote) memory.Note {
	return memory.Note{ID: r.ID, UserID: r.UserID, AssistantID: r.AssistantID, Text: r.Text, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}
