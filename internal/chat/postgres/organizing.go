// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// SetStatus implements chat.Store.
func (s *Store) SetStatus(ctx context.Context, st presence.Status) error {
	return schema.Err(s.q(ctx).UpsertStatus(ctx, gen.UpsertStatusParams{
		UserID: st.UserID, Emoji: st.Emoji, Text: st.Text, ExpiresAt: st.Until, UpdatedAt: st.UpdatedAt,
	}))
}

// SetStatusIfNone implements chat.Store.
func (s *Store) SetStatusIfNone(ctx context.Context, st presence.Status) (bool, error) {
	n, err := s.q(ctx).SetStatusIfNone(ctx, gen.SetStatusIfNoneParams{
		UserID: st.UserID, Emoji: st.Emoji, Text: st.Text, ExpiresAt: st.Until, UpdatedAt: st.UpdatedAt,
	})
	return n > 0, schema.Err(err)
}

// DeleteStatus implements chat.Store.
func (s *Store) DeleteStatus(ctx context.Context, userID uuid.UUID) error {
	return schema.Err(s.q(ctx).DeleteStatus(ctx, userID))
}

// StatusesOf implements presence.Store.
func (s *Store) StatusesOf(ctx context.Context, ids []uuid.UUID, now time.Time) ([]presence.Status, error) {
	rows, err := s.q(ctx).StatusesOf(ctx, gen.StatusesOfParams{UserIds: ids, Now: now})
	if err != nil {
		return nil, err
	}
	out := make([]presence.Status, len(rows))
	for i, r := range rows {
		out[i] = presence.Status{UserID: r.UserID, Emoji: r.Emoji, Text: r.Text, Until: r.ExpiresAt, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}

// InsertPin implements chat.Store.
func (s *Store) InsertPin(ctx context.Context, p organizing.Pin) (bool, error) {
	rows, err := s.q(ctx).InsertPin(ctx, gen.InsertPinParams{
		MessageID: p.Message.ID, ChannelID: p.Message.ChannelID, PinnedBy: p.PinnedBy, PinnedAt: p.PinnedAt,
	})
	return rows > 0, schema.Err(err)
}

// DeletePin implements chat.Store.
func (s *Store) DeletePin(ctx context.Context, messageID uuid.UUID) (bool, error) {
	rows, err := s.q(ctx).DeletePin(ctx, messageID)
	return rows > 0, schema.Err(err)
}

// CountPins implements chat.Store.
func (s *Store) CountPins(ctx context.Context, channelID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountPins(ctx, channelID)
	return int(n), schema.Err(err)
}

// Pins implements chat.Store.
func (s *Store) Pins(ctx context.Context, channelID uuid.UUID, limit int) ([]organizing.Pin, error) {
	rows, err := s.q(ctx).PinsOfChannel(ctx, gen.PinsOfChannelParams{ChannelID: channelID, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]organizing.Pin, len(rows))
	for i, r := range rows {
		out[i] = organizing.Pin{Message: schema.Message(r.ChatMessage), PinnedBy: r.PinnedBy, PinnedAt: r.PinnedAt}
	}
	return out, nil
}

// InsertSaved implements chat.Store.
func (s *Store) InsertSaved(ctx context.Context, saved organizing.Saved) (bool, error) {
	rows, err := s.q(ctx).InsertSaved(ctx, gen.InsertSavedParams{
		ID: saved.ID, UserID: saved.UserID, MessageID: saved.Message.ID, SavedAt: saved.SavedAt,
	})
	return rows > 0, schema.Err(err)
}

// DeleteSaved implements chat.Store.
func (s *Store) DeleteSaved(ctx context.Context, userID, messageID uuid.UUID) (bool, error) {
	rows, err := s.q(ctx).DeleteSaved(ctx, gen.DeleteSavedParams{UserID: userID, MessageID: messageID})
	return rows > 0, schema.Err(err)
}

// SavedOf implements chat.Store.
func (s *Store) SavedOf(ctx context.Context, userID, before uuid.UUID, limit int) ([]organizing.Saved, error) {
	rows, err := s.q(ctx).SavedOfUser(ctx, gen.SavedOfUserParams{UserID: userID, ID: before, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]organizing.Saved, len(rows))
	for i, r := range rows {
		out[i] = organizing.Saved{ID: r.SavedID, UserID: userID, Message: schema.Message(r.ChatMessage), SavedAt: r.SavedAt}
	}
	return out, nil
}

// SavedAmong implements chat.Store.
func (s *Store) SavedAmong(ctx context.Context, userID uuid.UUID, messageIDs []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).SavedAmong(ctx, gen.SavedAmongParams{UserID: userID, MessageIds: messageIDs})
}

// SharingWith implements presence.Store.
func (s *Store) SharingWith(ctx context.Context, userID uuid.UUID, ids []uuid.UUID, reach presence.Reach) ([]uuid.UUID, error) {
	return s.q(ctx).SharingWith(ctx, gen.SharingWithParams{UserIds: ids, UserID: userID, Limited: reach.Limited, Within: reach.Channels})
}

// Large implements presence.Store.
func (s *Store) Large(ctx context.Context, channelID uuid.UUID) (bool, error) {
	return s.q(ctx).ChannelIsLarge(ctx, channelID)
}

// CoMembers implements chat.Store.
func (s *Store) CoMembers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).CoMembers(ctx, userID)
}
