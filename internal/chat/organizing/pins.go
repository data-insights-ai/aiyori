// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package organizing

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MaxPins is how many messages a channel may have pinned at once.
const MaxPins = 100

// Pin is a message pinned to its channel.
type Pin struct {
	Message  chat.Message
	PinnedBy uuid.UUID
	PinnedAt time.Time
}

// PinView is a pin with its message's text, thread and files.
type PinView struct {
	Message  chat.MessageView
	PinnedBy uuid.UUID
	PinnedAt time.Time
}

// Pin pins a message to its channel. Who may pin follows who may post:
// members of a channel that takes messages (not archived, no direct one
// with a deactivated person). A system line is no message to pin. Pinning
// a pinned message changes nothing.
func (s *Service) Pin(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.pinAccess(ctx, messageID)
	if err != nil {
		return err
	}
	if m.Deleted() {
		return fmt.Errorf("%w: the message is deleted", chat.ErrConflict)
	}
	if m.System != nil {
		return chat.ErrSystemMessage
	}
	if err := s.k.Postable(ctx, a, chat.ActPost); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// The lock keeps two pins at once from passing MaxPins, and a
		// removal from landing before the pin (StillMemberIn).
		c, err := tx.ChannelForUpdate(ctx, m.ChannelID)
		if err != nil {
			return err
		}
		if err := chat.StillMemberIn(ctx, tx, a, c); err != nil {
			return err
		}
		n, err := tx.CountPins(ctx, m.ChannelID)
		if err != nil {
			return err
		}
		if n >= MaxPins {
			return fmt.Errorf("%w: a channel has at most %d pinned messages", chat.ErrConflict, MaxPins)
		}
		added, err := tx.InsertPin(ctx, Pin{Message: m, PinnedBy: a.Caller.UserID, PinnedAt: s.k.Now()})
		if err != nil || !added {
			return err
		}
		events.Add(chat.MessageEvent(chat.MessagePinned, m))
		return nil
	})
}

// Unpin takes a message's pin away; the same people may as pin.
func (s *Service) Unpin(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.pinAccess(ctx, messageID)
	if err != nil {
		return err
	}
	if err := s.k.Postable(ctx, a, chat.ActPost); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := chat.StillMember(ctx, tx, a); err != nil {
			return err
		}
		removed, err := tx.DeletePin(ctx, messageID)
		if err != nil || !removed {
			return err
		}
		events.Add(chat.MessageEvent(chat.MessageUnpinned, m))
		return nil
	})
}

func (s *Service) pinAccess(ctx context.Context, messageID uuid.UUID) (chat.Message, chat.Access, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return chat.Message{}, chat.Access{}, err
	}
	if !a.Joined() {
		return chat.Message{}, chat.Access{}, chat.ErrForbidden
	}
	if a.Channel.Archived() {
		return chat.Message{}, chat.Access{}, fmt.Errorf("%w: the channel is archived", chat.ErrConflict)
	}
	return m, a, nil
}

// Pins lists a channel's pinned messages, last pinned first, to whoever
// reads the channel; deleted messages are left out. An agent that is no
// member gets the pins of messages its grant reads (Access.Reads).
func (s *Service) Pins(ctx context.Context, channelID uuid.UUID) ([]PinView, error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return nil, err
	}
	pins, err := s.store.Pins(ctx, channelID, MaxPins)
	if err != nil {
		return nil, err
	}
	pins = slices.DeleteFunc(pins, func(p Pin) bool { return !a.Reads(p.Message) })
	messages := make([]chat.Message, len(pins))
	for i, p := range pins {
		messages[i] = p.Message
	}
	page, err := s.k.Page(ctx, a.Channel, messages, len(messages))
	if err != nil {
		return nil, err
	}
	out := make([]PinView, len(pins))
	for i, p := range pins {
		out[i] = PinView{Message: page.Items[i], PinnedBy: p.PinnedBy, PinnedAt: p.PinnedAt}
	}
	return out, nil
}
