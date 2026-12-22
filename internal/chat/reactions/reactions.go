// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/notices"
)

// React adds the caller's emoji to a message or reply, where they may post;
// reacting again changes nothing. A reaction is no message: it moves no
// read position and counts as nothing unread.
func (s *Service) React(ctx context.Context, messageID uuid.UUID, emoji string) error {
	emoji, err := normalizeEmoji(emoji)
	if err != nil {
		return err
	}
	if err := s.knownEmoji(ctx, emoji); err != nil {
		return err
	}
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if m.System != nil {
		return chat.ErrSystemMessage
	}
	if err := s.k.Postable(ctx, a, chat.ActReact); err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := chat.StillMember(ctx, tx, a); err != nil {
			return err
		}
		// The lock waits for a delete in flight and serializes the bound
		// on different emoji.
		m, err := tx.MessageForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		if err := roomFor(ctx, tx, m, emoji); err != nil {
			return err
		}
		added, err := tx.InsertReaction(ctx, chat.Reaction{MessageID: m.ID, Emoji: emoji, UserID: a.Caller.UserID, CreatedAt: s.k.Now()})
		if err != nil || !added {
			return err
		}
		events.Add(reactionEvent(chat.ReactionAdded, m, a.Caller.UserID))
		return notices.ReactionsChanged(ctx, tx, m, a.Caller.UserID)
	})
}

// Unreact takes the caller's emoji off a message; one that is absent
// changes nothing. Whoever reads the channel may take their own reaction
// back, also after leaving it or once it is archived.
func (s *Service) Unreact(ctx context.Context, messageID uuid.UUID, emoji string) error {
	emoji, err := normalizeEmoji(emoji)
	if err != nil {
		return err
	}
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	// A deleted message has none in the chat; a hold may keep its own
	// apart, which no answer here may give away.
	if m.Deleted() {
		return nil
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// A hold keeps what it covers (docs/explanation/legal-holds.md): the reaction leaves the
		// chat all the same, so no reader learns of the hold.
		covered, err := s.k.CoveredNow(ctx, tx, messageID)
		if err != nil {
			return err
		}
		var removed bool
		if covered {
			removed, err = tx.WithholdReaction(ctx, messageID, emoji, a.Caller.UserID, s.k.Now())
		} else {
			removed, err = tx.DeleteReaction(ctx, messageID, emoji, a.Caller.UserID)
		}
		if err != nil || !removed {
			return err
		}
		events.Add(reactionEvent(chat.ReactionRemoved, m, a.Caller.UserID))
		return notices.ReactionsChanged(ctx, tx, m, a.Caller.UserID)
	})
}

// roomFor refuses a reaction on a deleted message and a new emoji beyond
// [MaxEmojiPerMessage].
func roomFor(ctx context.Context, tx Store, m chat.Message, emoji string) error {
	if m.Deleted() {
		return fmt.Errorf("%w: the message is deleted", chat.ErrConflict)
	}
	used, err := tx.ReactionEmoji(ctx, m.ID)
	if err != nil {
		return err
	}
	if len(used) >= MaxEmojiPerMessage && !slices.Contains(used, emoji) {
		return fmt.Errorf("%w: emoji: a message holds at most %d different emoji", chat.ErrConflict, MaxEmojiPerMessage)
	}
	return nil
}

// reactionEvent names the message, its thread and who reacted; never the
// emoji, which the client refetches.
func reactionEvent(t chat.EventType, m chat.Message, userID uuid.UUID) chat.Event {
	ev := chat.MessageEvent(t, m)
	ev.UserID = userID
	return ev
}
