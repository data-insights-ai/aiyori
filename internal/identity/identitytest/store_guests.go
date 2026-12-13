// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
)

// AdmitGuest implements identity.Store.
func (s *Store) AdmitGuest(_ context.Context, g identity.Guest) error {
	defer s.lock()()
	if was, ok := s.data.guests[g.UserID]; ok {
		g.CreatedAt = was.CreatedAt
	}
	s.data.guests[g.UserID] = g
	return nil
}

// DeleteGuest implements identity.Store.
func (s *Store) DeleteGuest(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.guests, userID)
	return nil
}

// GuestsOf implements identity.Store.
func (s *Store) GuestsOf(_ context.Context, ids []uuid.UUID) ([]identity.Guest, error) {
	defer s.lock()()
	var out []identity.Guest
	for _, id := range ids {
		if g, ok := s.data.guests[id]; ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// SetGuestExpiry implements guests.Store.
func (s *Store) SetGuestExpiry(_ context.Context, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	g, ok := s.data.guests[userID]
	if !ok {
		return identity.ErrNotFound
	}
	g.ExpiresAt = at
	s.data.guests[userID] = g
	return nil
}

// ExpiredGuests implements guests.Store, as PostgreSQL orders them.
func (s *Store) ExpiredGuests(_ context.Context, now time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var due []identity.Guest
	for _, g := range s.data.guests {
		u := s.data.users[g.UserID]
		if !g.ExpiresAt.After(now) && u.Role == identity.RoleGuest && !u.Disabled {
			due = append(due, g)
		}
	}
	slices.SortFunc(due, func(a, b identity.Guest) int {
		return cmp.Or(a.ExpiresAt.Compare(b.ExpiresAt), a.UserID.Compare(b.UserID))
	})
	out := make([]uuid.UUID, 0, len(due))
	for _, g := range due[:min(len(due), guests.ExpiredRound)] {
		out = append(out, g.UserID)
	}
	return out, nil
}

// GuestChannels implements guests.Store: the channels of the guest
// invitation the account accepted last.
func (s *Store) GuestChannels(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var last *identity.Invite
	for id, by := range s.data.acceptedBy {
		i := s.data.invites[id]
		if by == userID && i.Role == identity.RoleGuest && (last == nil || i.AcceptedAt.After(*last.AcceptedAt)) {
			last = &i
		}
	}
	if last == nil {
		return nil, identity.ErrNotFound
	}
	return slices.Clone(last.ChannelIDs), nil
}
