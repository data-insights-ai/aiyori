// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Messages lists a channel's messages, newest first, older than before
// (the zero UUID for the newest), each with its thread. Replies are left
// out unless they were also sent to the channel.
func (s *Service) Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = paging.Limit(limit)
	messages, err := s.store.MessagesOfChannel(ctx, channelID, before, limit+1, a.Bounds())
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.k.Page(ctx, a.Channel, messages, limit)
}

// History lists every version of a message, oldest first; none for a
// deleted one.
func (s *Service) History(ctx context.Context, messageID uuid.UUID) ([]chat.Version, error) {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if a.Channel.Encrypted {
		return nil, chat.ErrEncrypted
	}
	if m.Deleted() {
		return []chat.Version{}, nil
	}
	return s.store.VersionsOfMessage(ctx, messageID)
}

// Replies lists the replies in the thread of rootID, newest first, older
// than before (the zero UUID for the newest). Whoever reads the channel
// reads its threads.
func (s *Service) Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	a, err := s.thread(ctx, rootID)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = paging.Limit(limit)
	replies, err := s.store.RepliesOf(ctx, rootID, before, limit+1, a.Bounds())
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return s.k.Page(ctx, a.Channel, replies, limit)
}
