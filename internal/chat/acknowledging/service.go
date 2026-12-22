// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package acknowledging is chat's acknowledgements, as in Mattermost: a
// thread's first message may ask its readers to acknowledge it
// (chat.Priority.RequestAck), and each member does so once, or takes it
// back. It builds on chat's kernel (chat.Kernel).
package acknowledging

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what acknowledging changes in chat's database; chat's postgres
// store implements it.
type Store interface {
	// HoldStore lets a withdrawal see whether a legal hold keeps the
	// message (Kernel.CoveredNow).
	chat.HoldStore
	// MemberHolder is what chat.StillMember reads.
	chat.MemberHolder
	// MessageForUpdate reads a message and locks it until the end of the
	// transaction.
	MessageForUpdate(ctx context.Context, id uuid.UUID) (chat.Message, error)
	// InsertAcknowledgement stores a; false when the person had
	// acknowledged the message already.
	InsertAcknowledgement(ctx context.Context, a chat.Acknowledgement) (bool, error)
	// DeleteAcknowledgement removes one person's acknowledgement; false
	// when there was none.
	DeleteAcknowledgement(ctx context.Context, messageID, userID uuid.UUID) (bool, error)
	// WithholdAcknowledgement removes one person's acknowledgement from
	// the chat and keeps it for the legal holds, withdrawn at at; false
	// when there was none.
	WithholdAcknowledgement(ctx context.Context, messageID, userID uuid.UUID, at time.Time) (bool, error)
}

// Service is what acknowledging does. Every method acts for the caller in
// the context (identity.PrincipalFrom).
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds acknowledging on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}

// Acknowledge records that the caller acknowledged a message that asks
// for it, as a member of a channel that takes messages, a reader of an
// announcement channel too; again changes nothing. A deleted message
// and one that asks for none are ErrConflict. Readers of the channel hear
// message.acknowledged.
func (s *Service) Acknowledge(ctx context.Context, messageID uuid.UUID) error {
	_, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if err := chat.Writable(a.Channel); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// A removal may commit after the checks before the transaction.
		if err := chat.StillMember(ctx, tx, a); err != nil {
			return err
		}
		// The lock waits for a delete in flight.
		m, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		if m.Deleted() || !m.Priority.RequestAck {
			return fmt.Errorf("%w: the message asks for no acknowledgement", chat.ErrConflict)
		}
		added, err := tx.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: m.ID, UserID: a.Caller.UserID, At: s.k.Now()})
		if err != nil || !added {
			return err
		}
		events.Add(event(chat.MessageAcknowledged, m, a.Caller.UserID))
		return nil
	})
}

// Unacknowledge takes the caller's acknowledgement back; one that is
// absent changes nothing. Whoever reads the channel may, also after
// leaving it or once it is archived.
func (s *Service) Unacknowledge(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	// As Unreact: a deleted message has none in the chat.
	if m.Deleted() {
		return nil
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// A hold keeps what it covers (docs/explanation/legal-holds.md): the acknowledgement
		// leaves the chat all the same, so no reader learns of the hold.
		covered, err := s.k.CoveredNow(ctx, tx, messageID)
		if err != nil {
			return err
		}
		var removed bool
		if covered {
			removed, err = tx.WithholdAcknowledgement(ctx, messageID, a.Caller.UserID, s.k.Now())
		} else {
			removed, err = tx.DeleteAcknowledgement(ctx, messageID, a.Caller.UserID)
		}
		if err != nil || !removed {
			return err
		}
		events.Add(event(chat.MessageUnacknowledged, m, a.Caller.UserID))
		return nil
	})
}

// event names the message and the person on the channel's topic.
func event(t chat.EventType, m chat.Message, userID uuid.UUID) chat.Event {
	ev := chat.MessageEvent(t, m)
	ev.UserID = userID
	return ev
}
