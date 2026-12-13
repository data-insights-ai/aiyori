// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// MarkRead records that the caller has read a channel up to and including
// messageID. A position older than the stored one changes nothing, so a
// tab that is behind cannot mark messages unread again; the same one
// records the time again, which reads an assistant's answer that closed
// there since (Store.ReadStates). The caller's other
// tabs refetch their unread counts.
func (s *Service) MarkRead(ctx context.Context, channelID, messageID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	m, err := s.store.MessageByID(ctx, messageID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("read position: %w", err)
	}
	// A reply only in its thread is not part of the channel's list, so it
	// cannot be where the reader is in the channel.
	if err != nil || m.ChannelID != channelID || (m.Reply() && !m.AlsoInChannel) {
		return fmt.Errorf("%w: messageId: not a message shown in this channel", chat.ErrInvalidInput)
	}
	at := s.k.Now()
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		events.Add(chat.Event{Type: chat.ChannelRead, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: channelID})
		if err := tx.MarkRead(ctx, channelID, a.Caller.UserID, messageID, at); err != nil {
			return err
		}
		// What the person read is no longer news in their notification center.
		return tx.Notify(ctx, notify.Seen{UserID: a.Caller.UserID, ChannelID: channelID, UpTo: messageID, At: at})
	})
}
