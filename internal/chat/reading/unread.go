// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MarkUnread marks a conversation unread from a message on, as if the
// caller had read only what came before it. A message shown in the
// channel moves the member's read position back to the shown message
// before it; a reply moves the caller's read position in its thread back
// to the reply before it, and makes them follow the thread; a reply also
// sent to the channel does both. Unlike MarkRead it moves back, since
// the person asks for it; a tab still showing the channel moves it
// forward again only when it reads further.
func (s *Service) MarkUnread(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	inChannel := !m.Reply() || m.AlsoInChannel
	if !m.Reply() && !a.Joined() {
		return chat.ErrForbidden
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if inChannel && a.Joined() {
			before, err := tx.MessagesOfChannel(ctx, m.ChannelID, m.ID, 1, nil)
			if err != nil {
				return err
			}
			if err := tx.SetReadPosition(ctx, m.ChannelID, a.Caller.UserID, firstID(before)); err != nil {
				return err
			}
			events.Add(chat.Event{Type: chat.ChannelRead, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: m.ChannelID})
		}
		if !m.Reply() {
			return nil
		}
		before, err := tx.RepliesOf(ctx, m.ThreadRootID, m.ID, 1, nil)
		if err != nil {
			return err
		}
		events.Add(chat.Event{Type: chat.ThreadRead, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID})
		return tx.SetThreadRead(ctx, m.ThreadRootID, a.Caller.UserID, firstID(before))
	})
}

// firstID is the id of the first message, zero for none.
func firstID(messages []chat.Message) uuid.UUID {
	if len(messages) == 0 {
		return uuid.UUID{}
	}
	return messages[0].ID
}
