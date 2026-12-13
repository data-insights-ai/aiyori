// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package guests

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// UpdateGuest sets when a guest's access ends, 1 to
// invitations.MaxGuestDays days from now; only admins may, from a browser
// session, as it gives access longer. A guest disabled by the sweep stays
// disabled until an admin enables it.
func (s *Service) UpdateGuest(ctx context.Context, userID uuid.UUID, until time.Time) (identity.User, error) {
	p, err := s.kernel.RequireAdminSession(ctx)
	if err != nil {
		return identity.User{}, err
	}
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return identity.User{}, err
	}
	if u.Role != identity.RoleGuest {
		return identity.User{}, fmt.Errorf("%w: userId: the account is no guest", identity.ErrConflict)
	}
	now := s.kernel.Now()
	if until.Before(now.AddDate(0, 0, 1)) || until.After(now.AddDate(0, 0, invitations.MaxGuestDays)) {
		return identity.User{}, fmt.Errorf("%w: guestUntil: 1 to %d days from now", identity.ErrInvalidInput, invitations.MaxGuestDays)
	}
	if err := s.store.SetGuestExpiry(ctx, userID, until); err != nil {
		return identity.User{}, err
	}
	s.kernel.Record(ctx, p, audit.GuestExtended, identity.UserTarget(userID), map[string]string{"until": until.UTC().Format(time.RFC3339)})
	u.GuestUntil = &until
	return u, nil
}

// ExpiredRound is the most guests ExpiredGuests lists at once
// (queries/guests.sql).
const ExpiredRound = 100

// DisableExpired disables the guests whose access ended, as an admin
// disabling them would (accounts.Disable), round after round until one
// finds fewer than ExpiredRound, and returns how many; the api's sweep
// runs it. It checks no caller.
func (s *Service) DisableExpired(ctx context.Context) (int, error) {
	total := 0
	for {
		due, err := s.store.ExpiredGuests(ctx, s.kernel.Now())
		if err != nil {
			return total, fmt.Errorf("expired guests: %w", err)
		}
		for _, id := range due {
			if _, err := accounts.Disable(ctx, s.kernel, id, nil); err != nil {
				return total, fmt.Errorf("disable guest %s: %w", id, err)
			}
			s.kernel.Record(ctx, identity.Principal{}, audit.UserDisabled, identity.UserTarget(id), map[string]string{"reason": "guest_expired"})
			total++
		}
		if len(due) < ExpiredRound || ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

// Channels are the channels a guest's invitation names, which chat adds
// it to (guest.admitted); none for an account that accepted no guest's
// invitation. It checks no caller.
func (s *Service) Channels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.store.GuestChannels(ctx, userID)
	if errors.Is(err, identity.ErrNotFound) {
		return nil, nil
	}
	return ids, err
}
