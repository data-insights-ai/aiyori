// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"bytes"
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// own is imports.Own on identity's people and pictures, notify's
// preferences and chat's presence, which each fill only what is still at
// its default.
type own struct {
	people   *people.Service
	pictures *pictures.Service
	notify   *preferences.Service
	presence *presence.Service
}

func (o own) ImportPreferences(ctx context.Context, userID uuid.UUID, p identity.Preferences) error {
	return o.people.ImportPreferences(ctx, userID, p)
}

func (o own) ImportAvatar(ctx context.Context, userID uuid.UUID, contentType string, image []byte) error {
	return o.pictures.ImportAvatar(ctx, userID, pictures.AvatarUpload{ContentType: contentType, Body: bytes.NewReader(image)})
}

func (o own) ImportNotifications(ctx context.Context, userID uuid.UUID, level string, keywords []string) error {
	return o.notify.ImportSettings(ctx, userID, notify.Level(level), keywords)
}

func (o own) ImportConversationNotifications(ctx context.Context, userID, channelID uuid.UUID, level string, muted bool) error {
	return o.notify.ImportChannel(ctx, userID, notify.ChannelSettings{ChannelID: channelID, Level: notify.Level(level), Muted: muted})
}

func (o own) ImportStatus(ctx context.Context, userID uuid.UUID, emoji, text string, until *time.Time) (bool, error) {
	return o.presence.ImportStatus(ctx, userID, presence.NewStatus{Emoji: emoji, Text: text, Until: until})
}

func (o own) StatusesImported(ctx context.Context, ids []uuid.UUID) error {
	return o.presence.StatusesImported(ctx, ids)
}
