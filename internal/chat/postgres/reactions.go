// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertReaction implements chat.Store.
func (s *Store) InsertReaction(ctx context.Context, r chat.Reaction) (bool, error) {
	n, err := s.q(ctx).InsertReaction(ctx, gen.InsertReactionParams{MessageID: r.MessageID, Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.CreatedAt})
	return n > 0, schema.Err(err)
}

// DeleteReaction implements chat.Store.
func (s *Store) DeleteReaction(ctx context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID) (bool, error) {
	n, err := s.q(ctx).DeleteReaction(ctx, gen.DeleteReactionParams{MessageID: messageID, Emoji: emoji, UserID: userID})
	return n > 0, err
}

// DeleteReactionsOfMessage implements chat.Store.
func (s *Store) DeleteReactionsOfMessage(ctx context.Context, messageID uuid.UUID) error {
	return s.q(ctx).DeleteReactionsOfMessage(ctx, messageID)
}

// ReactionsOf implements chat.Store.
func (s *Store) ReactionsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Reaction, error) {
	rows, err := s.q(ctx).ReactionsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]chat.Reaction{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], chat.Reaction{MessageID: r.MessageID, Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

// ReactionEmoji implements chat.Store.
func (s *Store) ReactionEmoji(ctx context.Context, messageID uuid.UUID) ([]string, error) {
	return s.q(ctx).ReactionEmoji(ctx, messageID)
}

// WithholdReaction implements reactions.Store.
func (s *Store) WithholdReaction(ctx context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).WithholdReaction(ctx, gen.WithholdReactionParams{MessageID: messageID, Emoji: emoji, UserID: userID, WithdrawnAt: at})
	return n > 0, err
}
