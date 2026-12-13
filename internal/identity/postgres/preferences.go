// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

func toPreferences(p gen.IdentityPreference) identity.Preferences {
	return identity.Preferences{
		Theme: p.Theme, Density: p.Density, Language: p.Language, TimeFormat: p.TimeFormat, SendKey: p.SendKey,
		LinkPreviews: p.LinkPreviews, UnreadSection: p.UnreadSection, JoinLeave: p.JoinLeave, PreviewMyLinks: p.PreviewMyLinks,
	}
}

// PreferencesOf implements identity.Store.
func (s *Store) PreferencesOf(ctx context.Context, userID uuid.UUID) (identity.Preferences, error) {
	p, err := s.q(ctx).PreferencesOf(ctx, userID)
	return toPreferences(p), notFound(err)
}

// UpdatePreferences implements identity.Store.
func (s *Store) UpdatePreferences(ctx context.Context, userID uuid.UUID, change people.PreferencesChange, at time.Time) (identity.Preferences, error) {
	initial := change.Apply(identity.DefaultPreferences)
	p, err := s.q(ctx).UpdatePreferences(ctx, gen.UpdatePreferencesParams{
		UserID: userID, Theme: initial.Theme, Density: initial.Density, Language: initial.Language,
		TimeFormat: initial.TimeFormat, SendKey: initial.SendKey, UpdatedAt: at,
		LinkPreviews: initial.LinkPreviews, UnreadSection: initial.UnreadSection, JoinLeave: initial.JoinLeave, PreviewMyLinks: initial.PreviewMyLinks,
		SetPreviewMyLinks: optBool(change.PreviewMyLinks),
		SetLinkPreviews:   optBool(change.LinkPreviews), SetUnreadSection: optBool(change.UnreadSection), SetJoinLeave: optBool(change.JoinLeave),
		SetTheme: change.Theme, SetDensity: change.Density, SetLanguage: change.Language,
		SetTimeFormat: change.TimeFormat, SetSendKey: change.SendKey,
	})
	return toPreferences(p), err
}

// optBool is a boolean the change may leave out, as sqlc takes it.
func optBool(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}
