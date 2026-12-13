// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

// AdmitGuest implements identity.Store.
func (s *Store) AdmitGuest(ctx context.Context, g identity.Guest) error {
	return s.q(ctx).AdmitGuest(ctx, gen.AdmitGuestParams{UserID: g.UserID, ExpiresAt: g.ExpiresAt, InvitedBy: g.InvitedBy, CreatedAt: g.CreatedAt})
}

// GuestsOf implements identity.Store. The work role's accounts-only
// store reads only when each term ends.
func (s *Store) GuestsOf(ctx context.Context, ids []uuid.UUID) ([]identity.Guest, error) {
	if s.accountsOnly {
		rows, err := s.q(ctx).GuestTermsOf(ctx, ids)
		return mapAll(rows, func(g gen.GuestTermsOfRow) identity.Guest {
			return identity.Guest{UserID: g.UserID, ExpiresAt: g.ExpiresAt}
		}), err
	}
	rows, err := s.q(ctx).GuestsOf(ctx, ids)
	return mapAll(rows, func(g gen.IdentityGuest) identity.Guest {
		return identity.Guest{UserID: g.UserID, ExpiresAt: g.ExpiresAt, InvitedBy: g.InvitedBy, CreatedAt: g.CreatedAt}
	}), err
}

// SetGuestExpiry implements identity.Store.
func (s *Store) SetGuestExpiry(ctx context.Context, userID uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).SetGuestExpiry(ctx, gen.SetGuestExpiryParams{UserID: userID, ExpiresAt: at})
	return one(rows, err, identity.ErrNotFound)
}

// DeleteGuest implements identity.Store.
func (s *Store) DeleteGuest(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteGuest(ctx, userID)
}

// ExpiredGuests implements identity.Store.
func (s *Store) ExpiredGuests(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).ExpiredGuests(ctx, now)
}

// GuestChannels implements identity.Store.
func (s *Store) GuestChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.q(ctx).GuestChannels(ctx, &userID)
	return ids, notFound(err)
}
