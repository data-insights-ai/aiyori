// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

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

// NamingMessages implements memory.Store.
func (s *Store) NamingMessages(ctx context.Context, people []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).NamingMessages(ctx, people)
}

// ErasePerson implements memory.Store, in the caller's transaction, which
// holds the holds lock (LockHolds).
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID, held memory.HeldCheck) (int, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return 0, errors.New("memory/postgres: ErasePerson outside InTx")
	}
	q := s.q(ctx)
	if err := q.EraseNotes(ctx, userID); err != nil {
		return 0, err
	}
	if err := forgetNames(ctx, q, []uuid.UUID{userID}, held); err != nil {
		return 0, err
	}
	kept, err := q.CountEntriesNaming(ctx, userID)
	return int(kept), err
}

// ForgetErased implements memory.Store, in the caller's transaction, which
// holds the holds lock (LockHolds).
func (s *Store) ForgetErased(ctx context.Context, people []uuid.UUID, held memory.HeldCheck) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("memory/postgres: ForgetErased outside InTx")
	}
	return forgetNames(ctx, s.q(ctx), people, held)
}

// forgetNames makes the entries name people no more, but those of a
// message held keeps or did not check.
func forgetNames(ctx context.Context, q *gen.Queries, people []uuid.UUID, held memory.HeldCheck) error {
	if held.Checked == nil {
		held.Checked = []uuid.UUID{} // ANY of NULL would keep every name
	}
	if err := q.ForgetOwner(ctx, gen.ForgetOwnerParams{UserIds: people, Checked: held.Checked, Keep: held.Keep}); err != nil {
		return err
	}
	if err := q.ForgetProposer(ctx, gen.ForgetProposerParams{UserIds: people, Checked: held.Checked, Keep: held.Keep}); err != nil {
		return err
	}
	if err := q.ForgetRequester(ctx, gen.ForgetRequesterParams{UserIds: people, Checked: held.Checked, Keep: held.Keep}); err != nil {
		return err
	}
	return q.ForgetConfirmer(ctx, gen.ForgetConfirmerParams{UserIds: people, Checked: held.Checked, Keep: held.Keep})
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

// NamedPeople implements memory.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).NamedPeople(ctx, gen.NamedPeopleParams{After: after, RowLimit: safecast.IntToInt32(limit)})
}
