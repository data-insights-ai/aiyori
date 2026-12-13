// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertMentions implements chat.Store.
func (s *Store) InsertMentions(ctx context.Context, m chat.Message, userIDs []uuid.UUID) error {
	return schema.Err(s.q(ctx).InsertMentions(ctx, gen.InsertMentionsParams{MessageID: m.ID, ChannelID: m.ChannelID, UserIds: userIDs}))
}

// MentionsOfMessage implements chat.Store.
func (s *Store) MentionsOfMessage(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).MentionsOfMessage(ctx, messageID)
}

// DeleteMentions implements chat.Store.
func (s *Store) DeleteMentions(ctx context.Context, messageID uuid.UUID, userIDs []uuid.UUID) error {
	return s.q(ctx).DeleteMentions(ctx, gen.DeleteMentionsParams{MessageID: messageID, UserIds: userIDs})
}

// BroadcastOf implements chat.Store.
func (s *Store) BroadcastOf(ctx context.Context, messageID uuid.UUID) (chat.Broadcast, error) {
	kinds, err := s.q(ctx).BroadcastOf(ctx, messageID)
	if err != nil || len(kinds) == 0 {
		return "", err
	}
	return chat.Broadcast(kinds[0]), nil
}

// SetBroadcast implements chat.Store.
func (s *Store) SetBroadcast(ctx context.Context, m chat.Message, b chat.Broadcast) error {
	if err := s.q(ctx).DeleteBroadcast(ctx, m.ID); err != nil || b == "" {
		return err
	}
	return s.q(ctx).InsertBroadcast(ctx, gen.InsertBroadcastParams{MessageID: m.ID, ChannelID: m.ChannelID, Kind: string(b)})
}
