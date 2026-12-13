// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// NewScheduled is what a message is scheduled with.
type NewScheduled struct {
	Place
	AlsoInChannel bool
	// Priority is posted with a thread's first message; a reply has none.
	Priority chat.Priority
	Markdown string
	// AttachmentIDs are the caller's uploads to the channel to post with it.
	AttachmentIDs []uuid.UUID
	SendAt        time.Time
}

// ScheduledChange is what an edit changes; nil keeps a field. A failed
// message is scheduled again by giving it a new SendAt.
type ScheduledChange struct {
	Markdown *string
	SendAt   *time.Time
}

// Schedule keeps a message to post as the caller at in.SendAt, to a place
// they may post to now, with the caller's uploads to that channel, which
// chat keeps for it until then (Uploads).
func (s *Service) Schedule(ctx context.Context, in NewScheduled) (Scheduled, error) {
	p, err := Poster(ctx)
	if err != nil {
		return Scheduled{}, err
	}
	text, err := s.checkedNew(ctx, in)
	if err != nil {
		return Scheduled{}, err
	}
	now := s.now()
	m := Scheduled{
		ID: uuid.NewV7(), UserID: p.UserID, KeyID: p.KeyID, Place: in.Place, AlsoInChannel: in.AlsoInChannel, Priority: in.Priority, Markdown: text,
		AttachmentIDs: in.AttachmentIDs, SendAt: in.SendAt, State: StateScheduled, CreatedAt: now, UpdatedAt: now,
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		n, err := tx.CountScheduled(ctx, p.UserID)
		if err != nil {
			return err
		}
		if n >= MaxScheduled {
			return fmt.Errorf("%w: at most %d scheduled messages at once", ErrConflict, MaxScheduled)
		}
		events.Add(scheduledEvent(m))
		return tx.InsertScheduled(ctx, m)
	})
	if err != nil {
		// Not stored: its files go back to the purge's own time.
		return Scheduled{}, errors.Join(err, s.release(ctx, p.UserID, m.AttachmentIDs))
	}
	return m, nil
}

// checkedNew checks a new message, keeps its files until its time, and
// returns its text.
func (s *Service) checkedNew(ctx context.Context, in NewScheduled) (string, error) {
	text, err := chat.NormalizeMarkdown(in.Markdown)
	if err != nil {
		return "", err
	}
	if in.AlsoInChannel && in.ThreadRootID == (uuid.UUID{}) {
		return "", fmt.Errorf("%w: alsoInChannel: only for a reply", ErrInvalidInput)
	}
	if err := in.Priority.Check(in.ThreadRootID != (uuid.UUID{})); err != nil {
		return "", err
	}
	if err := s.When("sendAt", in.SendAt); err != nil {
		return "", err
	}
	if err := s.chat.CanPost(ctx, in.ChannelID, chat.NewMessage{ThreadRootID: in.ThreadRootID, AlsoInChannel: in.AlsoInChannel, Markdown: text}); err != nil {
		return "", err
	}
	return text, s.keep(ctx, in.ChannelID, in.AttachmentIDs, in.SendAt)
}

// ScheduledMessage returns one of the caller's scheduled messages.
func (s *Service) ScheduledMessage(ctx context.Context, id uuid.UUID) (Scheduled, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Scheduled{}, err
	}
	m, err := s.store.Scheduled(ctx, p.UserID, id)
	if err == nil {
		err = Reach(p, m.ChannelID)
	}
	return m, err
}

// ScheduledMessages lists the caller's scheduled and failed messages by
// the time they are (or were) to be sent, after the cursor (empty for the
// first page).
func (s *Service) ScheduledMessages(ctx context.Context, cursor string, limit int) (Page, error) {
	return listPage(ctx, "scheduled", cursor, limit, s.store.ScheduledOf, func(m Scheduled) module.Key { return module.Key{At: m.SendAt, ID: m.ID} })
}

// UpdateScheduled changes the text or the time of one of the caller's
// messages that is not being sent. The caller must still be allowed to
// post the text there; a new time schedules a failed message again. Chat
// is asked before the row is locked, so no lock waits on another module;
// the change then applies only to the row as it was read.
func (s *Service) UpdateScheduled(ctx context.Context, id uuid.UUID, change ScheduledChange) (Scheduled, error) {
	p, err := Poster(ctx)
	if err != nil {
		return Scheduled{}, err
	}
	text, err := s.checkedChange(change)
	if err != nil {
		return Scheduled{}, err
	}
	before, err := s.store.Scheduled(ctx, p.UserID, id)
	if err == nil {
		err = Reach(p, before.ChannelID)
	}
	if err != nil {
		return Scheduled{}, err
	}
	if change.SendAt == nil && before.State == StateFailed {
		return Scheduled{}, fmt.Errorf("%w: sendAt: a failed message needs a new time", ErrInvalidInput)
	}
	m := applyChange(before, text, change.SendAt, s.now())
	if err := s.chat.CanPost(ctx, m.ChannelID, chat.NewMessage{ThreadRootID: m.ThreadRootID, AlsoInChannel: m.AlsoInChannel, Markdown: m.Markdown}); err != nil {
		return Scheduled{}, err
	}
	if change.SendAt != nil {
		// A new time keeps the files until then; those gone are dropped.
		if m.AttachmentIDs, err = s.keepAvailable(ctx, m); err != nil {
			return Scheduled{}, err
		}
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		current, err := s.changeable(ctx, tx, p.UserID, id)
		if err != nil {
			return err
		}
		if !current.UpdatedAt.Equal(before.UpdatedAt) {
			return fmt.Errorf("%w: the message changed meanwhile; read it again", ErrConflict)
		}
		events.Add(scheduledEvent(m))
		return tx.UpdateScheduled(ctx, m)
	})
	return m, err
}

// checkedChange checks a change on its own and returns its text, if any.
func (s *Service) checkedChange(change ScheduledChange) (string, error) {
	if change.Markdown == nil && change.SendAt == nil {
		return "", fmt.Errorf("%w: markdown or sendAt: a change changes at least one", ErrInvalidInput)
	}
	if change.SendAt != nil {
		if err := s.When("sendAt", *change.SendAt); err != nil {
			return "", err
		}
	}
	if change.Markdown == nil {
		return "", nil
	}
	return chat.NormalizeMarkdown(*change.Markdown)
}

func applyChange(m Scheduled, text string, sendAt *time.Time, now time.Time) Scheduled {
	if text != "" {
		m.Markdown = text
	}
	if sendAt != nil {
		m.SendAt, m.State, m.Failure = *sendAt, StateScheduled, ""
	}
	m.UpdatedAt = now
	return m
}

// CancelScheduled removes one of the caller's messages that is not being
// sent; it will not be posted.
func (s *Service) CancelScheduled(ctx context.Context, id uuid.UUID) error {
	p, err := Caller(ctx)
	if err != nil {
		return err
	}
	var files []uuid.UUID
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		m, err := s.changeable(ctx, tx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := Reach(p, m.ChannelID); err != nil {
			return err
		}
		files = m.AttachmentIDs
		events.Add(scheduledEvent(m))
		return tx.DeleteScheduled(ctx, id)
	})
	if err != nil {
		return err
	}
	// Canceled: a failure here only keeps the files until the send time.
	_ = s.release(ctx, p.UserID, files)
	return nil
}

// changeable locks one of the user's messages that no send attempt holds.
func (s *Service) changeable(ctx context.Context, tx Store, userID, id uuid.UUID) (Scheduled, error) {
	m, err := tx.ScheduledForUpdate(ctx, userID, id)
	if err != nil {
		return Scheduled{}, err
	}
	if m.Sending() {
		return Scheduled{}, fmt.Errorf("%w: the message is being sent", ErrConflict)
	}
	return m, nil
}

func scheduledEvent(m Scheduled) Event {
	return Event{Type: ScheduledChanged, UserID: m.UserID, ScheduledMessageID: m.ID}
}
