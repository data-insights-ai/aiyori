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

// MessageByOrigin implements chat.Store.
func (s *Store) MessageByOrigin(ctx context.Context, channelID, originID uuid.UUID) (chat.Message, error) {
	m, err := s.q(ctx).MessageByOrigin(ctx, gen.MessageByOriginParams{ChannelID: channelID, OriginID: &originID})
	return schema.Message(m), schema.Err(err)
}

// ForgetOriginAuthor implements chat.Store.
func (s *Store) ForgetOriginAuthor(ctx context.Context, channelID, authorID, originAuthorID uuid.UUID) (int64, error) {
	return s.q(ctx).ForgetOriginAuthor(ctx, gen.ForgetOriginAuthorParams{ChannelID: channelID, AuthorID: authorID, OriginAuthorID: &originAuthorID})
}

// SetOriginChangedAt implements chat.Store.
func (s *Store) SetOriginChangedAt(ctx context.Context, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).SetOriginChangedAt(ctx, gen.SetOriginChangedAtParams{ID: messageID, OriginChangedAt: &at})
}

// OriginExpired implements chat.Store.
func (s *Store) OriginExpired(ctx context.Context, channelID, originID uuid.UUID) (bool, error) {
	return s.q(ctx).OriginExpired(ctx, gen.OriginExpiredParams{ChannelID: channelID, OriginID: originID})
}

// DeleteExpiredOrigins implements chat.Store.
func (s *Store) DeleteExpiredOrigins(ctx context.Context, channelID uuid.UUID) error {
	return s.q(ctx).DeleteExpiredOrigins(ctx, channelID)
}

// SetNoPreviews implements chat.Store.
func (s *Store) SetNoPreviews(ctx context.Context, messageID uuid.UUID, off bool) error {
	return s.q(ctx).SetNoPreviews(ctx, gen.SetNoPreviewsParams{ID: messageID, NoPreviews: off})
}
