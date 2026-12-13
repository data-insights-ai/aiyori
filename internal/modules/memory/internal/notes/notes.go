// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notes

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// noteOwner is the caller, a person who owns the assistant: anyone
// else's notes, or an assistant they do not own, are ErrNotFound. Notes
// are in no channel, so a key limited to channels reaches none.
func (s *Service) noteOwner(ctx context.Context, assistantID uuid.UUID) (identity.Principal, error) {
	p, err := s.Person(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if p.Limited() {
		return identity.Principal{}, fmt.Errorf("%w: a key limited to channels reaches no notes", memory.ErrForbidden)
	}
	if assistantID == (uuid.UUID{}) {
		return p, nil
	}
	a, err := s.Accounts.AssistantAccount(ctx, assistantID)
	if err != nil || a.OwnerID == nil || *a.OwnerID != p.UserID {
		return identity.Principal{}, memory.ErrNotFound
	}
	return p, nil
}

// Notes lists the caller's notes for one of their assistants, oldest
// first: at most MaxNotes, so on one page.
func (s *Service) Notes(ctx context.Context, assistantID uuid.UUID) ([]memory.Note, error) {
	p, err := s.noteOwner(ctx, assistantID)
	if err != nil {
		return nil, err
	}
	return s.Store.NotesOf(ctx, p.UserID, assistantID)
}

// AddNote gives one of the caller's assistants a note to keep.
func (s *Service) AddNote(ctx context.Context, assistantID uuid.UUID, text string) (memory.Note, error) {
	p, err := s.noteOwner(ctx, assistantID)
	if err != nil {
		return memory.Note{}, err
	}
	if text, err = noteText(text); err != nil {
		return memory.Note{}, err
	}
	now := s.Now()
	n := memory.Note{ID: uuid.NewV7(), UserID: p.UserID, AssistantID: assistantID, Text: text, CreatedAt: now, UpdatedAt: now}
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		kept, err := tx.NotesOf(ctx, p.UserID, assistantID)
		if err != nil {
			return err
		}
		if len(kept) >= memory.MaxNotes {
			return fmt.Errorf("%w: at most %d notes for one assistant", memory.ErrConflict, memory.MaxNotes)
		}
		events.Add(noteEvent(n))
		return tx.InsertNote(ctx, n)
	})
	return n, err
}

// UpdateNote changes the text of one of the caller's notes.
func (s *Service) UpdateNote(ctx context.Context, id uuid.UUID, text string) (memory.Note, error) {
	p, err := s.noteOwner(ctx, uuid.UUID{})
	if err != nil {
		return memory.Note{}, err
	}
	if text, err = noteText(text); err != nil {
		return memory.Note{}, err
	}
	var n memory.Note
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		if n, err = tx.Note(ctx, p.UserID, id); err != nil {
			return err
		}
		n.Text, n.UpdatedAt = text, s.Now()
		events.Add(noteEvent(n))
		return tx.UpdateNote(ctx, n)
	})
	return n, err
}

// DeleteNote removes one of the caller's notes.
func (s *Service) DeleteNote(ctx context.Context, id uuid.UUID) error {
	p, err := s.noteOwner(ctx, uuid.UUID{})
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		n, err := tx.Note(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		events.Add(noteEvent(n))
		return tx.DeleteNote(ctx, p.UserID, id)
	})
}

func noteText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" || utf8.RuneCountInString(text) > maxNote || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: text: 1 to %d characters", memory.ErrInvalidInput, maxNote)
	}
	return text, nil
}

func noteEvent(n memory.Note) memory.Event {
	return memory.Event{Type: memory.NotesChanged, UserID: n.UserID, AssistantID: n.AssistantID, NoteID: n.ID}
}
