// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"
)

// Admission is what a realtime connection's token stands on, as one read
// gives it (Store.Admission).
type Admission struct {
	User User
	// GuestEnds is the end of a guest's access; nil without a guest's term.
	GuestEnds *time.Time
	// Key and Session are those the token names, when they are the
	// account's; nil when not asked for or not found.
	Key     *APIKey
	Session *Session
}

// Admit answers ErrUnauthenticated unless the account still signs in, as
// Authenticate and AuthenticateKey decide it (gone, disabled, a guest past
// its end), and the key or session the token names (a zero id names none)
// still works, is the account's and is no OAuth grant (docs/explanation/mcp-oauth.md: a
// grant's tokens are only for /api/v1/mcp, and its client may be refused
// since): a revoked key's connection does not come back (WithKeyRevoked),
// nor an ended session's (WithSessionsEnded).
// It reports whether the account is a guest. One read; realtime asks it
// on every connect and refresh. It checks no caller.
func (s *Service) Admit(ctx context.Context, userID, keyID, sessionID uuid.UUID) (guest bool, err error) {
	a, err := s.store.Admission(ctx, userID, named(keyID), named(sessionID))
	if errors.Is(err, ErrNotFound) {
		return false, ErrUnauthenticated
	}
	if err != nil {
		return false, fmt.Errorf("look up account: %w", err)
	}
	now := s.now()
	switch {
	case !signsIn(a.User, a.GuestEnds, now):
	case keyID != (uuid.UUID{}) && (a.Key == nil || a.Key.Revoked || a.Key.ClientID != nil || !now.Before(a.Key.ExpiresAt)):
	case sessionID != (uuid.UUID{}) && (a.Session == nil || !s.live(*a.Session, now)):
	default:
		return a.User.Role == RoleGuest, nil
	}
	return false, ErrUnauthenticated
}

// signsIn reports whether an account signs in at now: enabled and, for a
// guest (docs/explanation/guests.md), before guestEnds, the end of its access.
func signsIn(u User, guestEnds *time.Time, now time.Time) bool {
	if u.Disabled {
		return false
	}
	return u.Role != RoleGuest || guestEnds != nil && now.Before(*guestEnds)
}

// named is a credential's id for Store.Admission: nil for none.
func named(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}
