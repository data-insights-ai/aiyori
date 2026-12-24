// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Confirm makes a proposal count, with the caller's edits: a person who
// may post in its channel. A confirmed action item needs an owner who
// reads the channel and a due date; its owner hears of it in their inbox
// and is reminded on that date.
func (s *Service) Confirm(ctx context.Context, id uuid.UUID, edit memory.Change) (memory.Entry, error) {
	if edit.Closed != nil {
		return memory.Entry{}, fmt.Errorf("%w: closed: a proposal is confirmed open", memory.ErrInvalidInput)
	}
	return s.change(ctx, id, func(p identity.Principal, e memory.Entry) (memory.Entry, error) {
		if edit.Text != nil || edit.OwnerID != nil {
			if err := s.RefuseOthersInDemo(p, e); err != nil {
				return memory.Entry{}, err
			}
		}
		if e.State != memory.StateProposed {
			return memory.Entry{}, fmt.Errorf("%w: the entry is confirmed already", memory.ErrConflict)
		}
		e, err := s.edited(ctx, e, edit)
		if err != nil {
			return memory.Entry{}, err
		}
		if e.Kind == memory.KindActionItem && !e.DueAt.IsZero() {
			if err := s.due(e.DueAt); err != nil {
				return memory.Entry{}, fmt.Errorf("%w: the proposed due date passed; give a new one", err)
			}
		}
		e.State, e.ConfirmedBy, e.ConfirmedAt = memory.StateConfirmed, p.UserID, s.Now()
		return e, nil
	})
}

// Update changes an entry: its text, an action item's owner or due date,
// and whether a question or action item in effect is closed.
func (s *Service) Update(ctx context.Context, id uuid.UUID, edit memory.Change) (memory.Entry, error) {
	if edit.Text == nil && edit.OwnerID == nil && edit.DueAt == nil && edit.Closed == nil {
		return memory.Entry{}, fmt.Errorf("%w: a change changes at least one field", memory.ErrInvalidInput)
	}
	return s.change(ctx, id, func(p identity.Principal, e memory.Entry) (memory.Entry, error) {
		if err := s.RefuseOthersInDemo(p, e); err != nil {
			return memory.Entry{}, err
		}
		return s.updated(ctx, e, edit)
	})
}

// updated is e with Update's edit applied and checked, closing or
// reopening it included.
func (s *Service) updated(ctx context.Context, e memory.Entry, edit memory.Change) (memory.Entry, error) {
	e, err := s.edited(ctx, e, edit)
	if err != nil || edit.Closed == nil {
		return e, err
	}
	switch {
	case !e.InEffect() || e.Kind == memory.KindDecision:
		return memory.Entry{}, fmt.Errorf("%w: closed: a question or action item in effect only", memory.ErrInvalidInput)
	case *edit.Closed && !e.Closed():
		e.ClosedAt, e.ClosedBy = s.Now(), uuid.UUID{}
	case !*edit.Closed && e.Closed():
		e.ClosedAt, e.ClosedBy = time.Time{}, uuid.UUID{}
		if e.Kind == memory.KindActionItem {
			if err := s.due(e.DueAt); err != nil {
				return memory.Entry{}, fmt.Errorf("%w: reopening needs a new due date", err)
			}
		}
	}
	return e, nil
}

// edited is e with the edit applied and checked; the due date only when
// it changes, so a past one stays on a closed action item, and not the
// link, whose message may be gone since.
func (s *Service) edited(ctx context.Context, e memory.Entry, edit memory.Change) (memory.Entry, error) {
	if edit.Text != nil {
		e.Text = *edit.Text
	}
	if edit.OwnerID != nil {
		e.OwnerID = *edit.OwnerID
	}
	due := e.DueAt
	if edit.DueAt != nil {
		due = *edit.DueAt
	}
	// Only what changes is checked: an owner erased or a date passed since
	// stays on an item that is closed or edited.
	check := e
	check.OwnerID, check.DueAt = uuid.UUID{}, time.Time{}
	if edit.OwnerID != nil {
		check.OwnerID = e.OwnerID
	}
	if edit.DueAt != nil {
		check.DueAt = due
	}
	text, err := s.assigned(ctx, check, e.Text)
	if err != nil {
		return memory.Entry{}, err
	}
	e.Text, e.DueAt, e.UpdatedAt = text, due, s.Now()
	return e, nil
}

// Delete removes an entry: rejects a proposal, or forgets a confirmed one.
// A legal hold that covers it keeps it (memory.Service.Keep).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := s.Person(ctx)
	if err != nil {
		return err
	}
	if _, err := s.keeper(ctx, id); err != nil {
		return err
	}
	var gone memory.Entry
	err = s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		e, err := tx.EntryForUpdate(ctx, id)
		if err != nil {
			return err
		}
		gone = e
		if err := s.Keep(ctx, tx, p.UserID, true, e); err != nil {
			return err
		}
		if err := tellOwner(ctx, tx, p.UserID, e, memory.Entry{}); err != nil {
			return err
		}
		events.Add(memory.EntryEvent(e, memory.ChangeRemoved))
		if err := memory.TellDecided(ctx, tx, events, e, true, s.Now()); err != nil {
			return err
		}
		return tx.DeleteEntry(ctx, id)
	})
	if err != nil {
		return err
	}
	s.DropReminder(ctx, gone)
	return nil
}

// keeper reads an entry for a change by the caller, who must be able to
// post in its channel: those who may write there keep its record. A
// reader who may not post gets chat's ErrForbidden, anyone else
// ErrNotFound.
func (s *Service) keeper(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	e, err := s.Store.Entry(ctx, id)
	if err != nil {
		return memory.Entry{}, err
	}
	if err := s.Chat.CanPost(ctx, e.ChannelID, chat.NewMessage{}); err != nil {
		if errors.Is(err, chat.ErrNotFound) {
			return memory.Entry{}, memory.ErrNotFound
		}
		return memory.Entry{}, err
	}
	return e, nil
}
