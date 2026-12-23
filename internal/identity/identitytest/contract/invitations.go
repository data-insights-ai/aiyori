// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// invitationsCases are what an invitations.Store holds of invitations.
var invitationsCases = cases{
	{"an invitation keeps what it was made with; an address has one pending", inviteStorage},
	{"an invitation is accepted once and only in time", inviteAcceptance},
	{"an address's pending or expired invitations are revoked, an issuer's open ones", inviteRevocation},
}

// invite stores a member's invitation for email, made at minute by
// creator and expiring at expires.
func invite(t *testing.T, s Store, email string, creator *uuid.UUID, minute, expires int) identity.Invite {
	t.Helper()
	i := identity.Invite{
		ID: uuid.NewV7(), Email: email, Role: identity.RoleMember, TokenHash: Handle(), CreatedBy: creator,
		CreatedAt: At(minute), ExpiresAt: At(expires),
	}
	if err := s.InsertInvite(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	return i
}

func inviteStorage(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	channels := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	guest := identity.Invite{
		ID: uuid.NewV7(), Email: "gus@partner.example", Role: identity.RoleGuest, TokenHash: Handle(), CreatedBy: &ada.ID, CreatedAt: At(2), ExpiresAt: At(60),
		AdminOnly: true, ChannelIDs: channels, GuestUntil: new(At(600)), Mailed: true,
	}
	if err := s.InsertInvite(ctx, guest); err != nil {
		t.Fatal(err)
	}
	got := Must(s.InviteByID(ctx, guest.ID))(t)
	if got.Email != guest.Email || got.Role != identity.RoleGuest || string(got.TokenHash) != string(guest.TokenHash) || got.CreatedBy == nil ||
		*got.CreatedBy != ada.ID || !got.CreatedAt.Equal(At(2)) || !got.ExpiresAt.Equal(At(60)) || got.AcceptedAt != nil || got.RevokedAt != nil ||
		!got.AdminOnly || !slices.Equal(got.ChannelIDs, channels) || got.GuestUntil == nil || !got.GuestUntil.Equal(At(600)) || !got.Mailed {
		t.Errorf("by id: %+v", got)
	}
	if got := Must(s.InviteByTokenHash(ctx, guest.TokenHash))(t); got.ID != guest.ID {
		t.Errorf("by token: %v", got.ID)
	}
	_, err := s.InviteByID(ctx, uuid.NewV7())
	NotFound(t, "an unknown invitation", err)
	_, err = s.InviteByTokenHash(ctx, Handle())
	NotFound(t, "an unknown token", err)
	twin := guest
	twin.ID, twin.TokenHash = uuid.NewV7(), Handle()
	if err := s.InsertInvite(ctx, twin); !errors.Is(err, identity.ErrPendingInvite) {
		t.Errorf("a second pending invitation: %v, want ErrPendingInvite", err)
	}
}

func inviteAcceptance(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	live := invite(t, s, "zed@example.org", nil, 3, 60)
	if err := s.AcceptInvite(ctx, live.ID, ada.ID, At(4)); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.InviteByID(ctx, live.ID))(t); got.AcceptedAt == nil || !got.AcceptedAt.Equal(At(4)) {
		t.Errorf("accepted: %+v", got)
	}
	if err := s.AcceptInvite(ctx, live.ID, bob.ID, At(5)); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a second acceptance: %v, want ErrInviteInvalid", err)
	}
	expired := invite(t, s, "zoe@example.org", nil, 3, 10)
	if err := s.AcceptInvite(ctx, expired.ID, bob.ID, At(10)); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("an acceptance at expiry: %v, want ErrInviteInvalid", err)
	}
	revoked := invite(t, s, "zia@example.org", nil, 3, 60)
	if err := s.RevokePendingInvites(ctx, revoked.Email, At(4)); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptInvite(ctx, revoked.ID, bob.ID, At(5)); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a revoked invitation accepted: %v, want ErrInviteInvalid", err)
	}
}

func inviteRevocation(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	expired, pending := invite(t, s, "zed@example.org", nil, 2, 5), invite(t, s, "zoe@example.org", nil, 2, 60)
	if err := s.RevokeExpiredInvites(ctx, pending.Email, At(6)); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeExpiredInvites(ctx, expired.Email, At(6)); err != nil {
		t.Fatal(err)
	}
	revoked := func(i identity.Invite) bool { return Must(s.InviteByID(ctx, i.ID))(t).RevokedAt != nil }
	if !revoked(expired) || revoked(pending) {
		t.Error("revoking the expired invitations: the expired one kept, or the pending one revoked")
	}
	// The expired one no longer blocks a new invitation for its address.
	replacement := invite(t, s, expired.Email, nil, 7, 60)
	if err := s.RevokePendingInvites(ctx, replacement.Email, At(8)); err != nil {
		t.Fatal(err)
	}
	if !revoked(replacement) || revoked(pending) {
		t.Error("revoking an address's pending invitations: it kept one, or revoked another address's")
	}
	byAda, byBob := invite(t, s, "zia@example.org", &ada.ID, 9, 60), invite(t, s, "zoa@example.org", &bob.ID, 9, 60)
	accepted := invite(t, s, "zev@example.org", &ada.ID, 9, 60)
	if err := s.AcceptInvite(ctx, accepted.ID, bob.ID, At(10)); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeInvitesIssuedBy(ctx, ada.ID, At(11)); err != nil {
		t.Fatal(err)
	}
	if !revoked(byAda) || revoked(byBob) || revoked(accepted) {
		t.Error("revoking ada's invitations: kept her open one, or revoked another's or an accepted one")
	}
}
