// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// endedCases are what a records.Store deletes of access that is over.
var endedCases = cases{
	{"sessions and keys go once they ended by the time given, however they ended", endedSessionsAndKeys},
	{"invitations go once they ended by the time given, but those of a guest", endedInvitations},
}

// sweepEnded deletes a row of each kind at a time what ended by minute
// 100, or for a session was last used by minute 50.
func sweepEnded(t *testing.T, s Store) {
	t.Helper()
	for Must(s.DeleteEndedAccess(t.Context(), At(100), At(50), 1))(t) > 0 {
	}
}

// goneOrKept checks for each id whether get still finds it.
func goneOrKept[T any](t *testing.T, get func(context.Context, uuid.UUID) (T, error), gone, kept map[string]uuid.UUID) {
	t.Helper()
	for what, id := range gone {
		if _, err := get(t.Context(), id); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("%s: %v, want it deleted", what, err)
		}
	}
	for what, id := range kept {
		if _, err := get(t.Context(), id); err != nil {
			t.Errorf("%s: %v, want it kept", what, err)
		}
	}
}

func endedSessionsAndKeys(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	newSession := func(seen, expires int) uuid.UUID {
		x := identity.Session{ID: uuid.NewV7(), TokenHash: Handle(), UserID: ada.ID, CreatedAt: At(1), LastSeenAt: At(seen), ExpiresAt: At(expires)}
		if err := s.InsertSession(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	newKey := func(expires int) uuid.UUID {
		k := identity.APIKey{
			ID: uuid.NewV7(), UserID: ada.ID, Name: "key", SecretHash: Handle(), Scopes: []string{identity.ScopeIdentityRead},
			CreatedAt: At(1), ExpiresAt: At(expires),
		}
		if err := s.InsertAPIKey(ctx, k); err != nil {
			t.Fatal(err)
		}
		return k.ID
	}
	early, late, earlyKey, lateKey := newSession(60, 900), newSession(60, 900), newKey(900), newKey(900)
	for _, err := range []error{
		s.RevokeSession(ctx, early, ada.ID, At(100)), s.RevokeSession(ctx, late, ada.ID, At(101)),
		s.RevokeAPIKey(ctx, earlyKey, ada.ID, At(100)), s.RevokeAPIKey(ctx, lateKey, ada.ID, At(101)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	sessions := map[string]uuid.UUID{"revoked": early, "expired": newSession(60, 100), "idle": newSession(50, 900)}
	stay := map[string]uuid.UUID{"revoked later": late, "expired later": newSession(60, 101), "live": newSession(51, 900)}
	keys := map[string]uuid.UUID{"a revoked key": earlyKey, "an expired key": newKey(100)}
	keysStay := map[string]uuid.UUID{"a key revoked later": lateKey, "a live key": newKey(900)}
	sweepEnded(t, s)
	goneOrKept(t, s.SessionByID, sessions, stay)
	goneOrKept(t, s.APIKeyByID, keys, keysStay)
}

func endedInvitations(t *testing.T, s Store) {
	ctx := t.Context()
	ada, gus := Person(t, s, "Ada", 1), Person(t, s, "Gus", 1)
	accepted, revoked := invite(t, s, ada.Email, nil, 2, 900), invite(t, s, "cy@example.org", nil, 2, 900)
	guests := identity.Invite{
		ID: uuid.NewV7(), Email: gus.Email, Role: identity.RoleGuest, TokenHash: Handle(), CreatedBy: &ada.ID,
		CreatedAt: At(2), ExpiresAt: At(90), ChannelIDs: []uuid.UUID{uuid.NewV7()}, GuestUntil: new(At(9000)),
	}
	for _, err := range []error{
		s.AcceptInvite(ctx, accepted.ID, ada.ID, At(100)), s.RevokePendingInvites(ctx, revoked.Email, At(100)),
		s.InsertInvite(ctx, guests), s.AcceptInvite(ctx, guests.ID, gus.ID, At(3)),
		s.AdmitGuest(ctx, identity.Guest{UserID: gus.ID, ExpiresAt: At(9000), InvitedBy: &ada.ID, CreatedAt: At(3)}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	gone := map[string]uuid.UUID{
		"accepted": accepted.ID, "revoked": revoked.ID, "expired": invite(t, s, "eve@example.org", nil, 2, 100).ID,
	}
	kept := map[string]uuid.UUID{"pending": invite(t, s, "pat@example.org", nil, 2, 900).ID, "a guest's": guests.ID}
	sweepEnded(t, s)
	goneOrKept(t, s.InviteByID, gone, kept)
	if err := s.DeleteGuest(ctx, gus.ID); err != nil {
		t.Fatal(err)
	}
	sweepEnded(t, s)
	goneOrKept(t, s.InviteByID, map[string]uuid.UUID{"a former guest's": guests.ID}, nil)
}
