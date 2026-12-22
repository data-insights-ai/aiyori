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

func toProfile(p gen.IdentityProfile) identity.Profile {
	out := identity.Profile{
		UserID: p.UserID, Title: p.Title, Pronouns: p.Pronouns, TimeZone: p.TimeZone, Phone: p.Phone,
		TimeZoneHidden: p.TimeZoneHidden, EmailVisible: p.EmailVisible, UpdatedAt: p.UpdatedAt,
	}
	if p.AvatarVersion != nil {
		// The sign-on picture is shown exactly under its own version; any
		// other is an upload.
		out.Avatar, out.AvatarSource = *p.AvatarVersion, identity.AvatarUploaded
		if p.AvatarPictureVersion != nil && *p.AvatarPictureVersion == *p.AvatarVersion {
			out.AvatarSource = identity.AvatarSignOn
		}
	}
	out.AvatarPicture = p.AvatarPicture
	return out
}

// ProfileOf implements identity.Store.
func (s *Store) ProfileOf(ctx context.Context, userID uuid.UUID) (identity.Profile, error) {
	p, err := s.q(ctx).ProfileOf(ctx, userID)
	return toProfile(p), notFound(err)
}

// ProfilesOf implements identity.Store.
func (s *Store) ProfilesOf(ctx context.Context, ids []uuid.UUID) ([]identity.Profile, error) {
	rows, err := s.q(ctx).ProfilesOf(ctx, ids)
	return mapAll(rows, toProfile), err
}

// ChangeProfile implements identity.Store.
func (s *Store) ChangeProfile(ctx context.Context, userID uuid.UUID, c people.ProfileChange, at time.Time) error {
	return s.q(ctx).ChangeProfile(ctx, gen.ChangeProfileParams{
		UserID: userID, Title: c.Title, Pronouns: c.Pronouns, TimeZone: c.TimeZone, Phone: c.Phone,
		TimeZoneHidden: optionalBool(c.TimeZoneHidden), EmailVisible: optionalBool(c.EmailVisible), UpdatedAt: at,
	})
}

// optionalBool is a field of a change, NULL when it was not sent.
func optionalBool(b *bool) pgtype.Bool {
	return pgtype.Bool{Bool: b != nil && *b, Valid: b != nil}
}

// SetAvatar implements pictures.Store.
func (s *Store) SetAvatar(ctx context.Context, userID, version uuid.UUID, at time.Time) error {
	return s.q(ctx).SetAvatar(ctx, gen.SetAvatarParams{UserID: userID, AvatarVersion: &version, UpdatedAt: at})
}

// SetSignOnAvatar implements pictures.Store.
func (s *Store) SetSignOnAvatar(ctx context.Context, userID, version uuid.UUID, picture []byte, at time.Time) (bool, error) {
	return s.q(ctx).SetSignOnAvatar(ctx, gen.SetSignOnAvatarParams{UserID: userID, AvatarVersion: &version, AvatarPicture: picture, UpdatedAt: at})
}

// RemoveAvatar implements pictures.Store.
func (s *Store) RemoveAvatar(ctx context.Context, userID uuid.UUID, at time.Time) (identity.AvatarSource, error) {
	uploaded, err := s.q(ctx).RemoveAvatar(ctx, gen.RemoveAvatarParams{UserID: userID, UpdatedAt: at})
	switch {
	case err != nil:
		return "", notFound(err)
	case uploaded:
		return identity.AvatarUploaded, nil
	}
	return identity.AvatarSignOn, nil
}

// SetDisplayName implements identity.Store.
func (s *Store) SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error {
	rows, err := s.q(ctx).SetDisplayName(ctx, gen.SetDisplayNameParams{ID: userID, DisplayName: name})
	return one(rows, err, identity.ErrNotFound)
}
