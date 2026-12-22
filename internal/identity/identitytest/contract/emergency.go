// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
)

// emergencyCases are what an emergency.Store holds of the emergency
// accounts and of turning "SSO only" on.
var emergencyCases = cases{
	{"the emergency accounts are replaced as a whole and keep their order", emergencyAccounts},
	{"SSO only ends the passkeys of all but guests and emergency accounts, as counted", ssoOnly},
}

func emergencyAccounts(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob, cy := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2), Person(t, s, "Cy", 3)
	if got := Must(s.EmergencyAccounts(ctx))(t); len(got) != 0 {
		t.Errorf("at first %v", got)
	}
	if err := s.SetEmergencyAccounts(ctx, []uuid.UUID{ada.ID}, At(4)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEmergencyAccounts(ctx, []uuid.UUID{cy.ID, bob.ID}, At(5)); err != nil {
		t.Fatal(err)
	}
	want := []uuid.UUID{cy.ID, bob.ID}
	if got := Must(s.EmergencyAccounts(ctx))(t); !slices.Equal(got, want) {
		t.Errorf("replaced %v, want %v", got, want)
	}
	if err := s.DeleteEmergencyAccount(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.EmergencyAccounts(ctx))(t); !slices.Equal(got, []uuid.UUID{cy.ID}) {
		t.Errorf("after one left %v", got)
	}
}

// ssoOnlyWorkspace is Ada, an admin and the emergency account, Bob, a
// member, and Gus, a guest, each with a passkey and a live session it
// started; Bob has a second passkey whose session expired. It returns them
// and Bob's live session.
func ssoOnlyWorkspace(t *testing.T, s Store) (ada, bob, gus identity.User, bobs identity.Session) {
	t.Helper()
	ctx := t.Context()
	ada, bob, gus = Person(t, s, "Ada", 1), Person(t, s, "Bob", 2), Person(t, s, "Gus", 3)
	if err := s.SetUserRole(ctx, gus.ID, identity.RoleGuest); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEmergencyAccounts(ctx, []uuid.UUID{ada.ID}, At(4)); err != nil {
		t.Fatal(err)
	}
	for _, u := range []identity.User{ada, bob, gus} {
		p := passkey(t, s, u.ID, "laptop", 5)
		x := session(t, s, u.ID, &p.ID, 6)
		if u.ID == bob.ID {
			bobs = x
		}
	}
	spare := passkey(t, s, bob.ID, "phone", 7)
	expired := identity.Session{ID: uuid.NewV7(), TokenHash: Handle(), UserID: bob.ID, CreatedAt: At(0), LastSeenAt: At(0), ExpiresAt: At(8), Passkey: &spare.ID}
	if err := s.InsertSession(ctx, expired); err != nil {
		t.Fatal(err)
	}
	return ada, bob, gus, bobs
}

func ssoOnly(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob, gus, bobs := ssoOnlyWorkspace(t, s)
	pending := invite(t, s, "zed@example.org", &ada.ID, 9, 600)
	invite(t, s, "op@example.org", nil, 9, 600)
	guestInvite := identity.Invite{
		ID: uuid.NewV7(), Email: "gia@example.org", Role: identity.RoleGuest, TokenHash: Handle(), CreatedBy: &ada.ID,
		CreatedAt: At(9), ExpiresAt: At(600), ChannelIDs: []uuid.UUID{uuid.NewV7()}, GuestUntil: new(At(6000)),
	}
	if err := s.InsertInvite(ctx, guestInvite); err != nil {
		t.Fatal(err)
	}
	now := At(10)
	if got := Must(s.SSOOnlyEffect(ctx, now))(t); got != (emergency.Effect{Sessions: 1, Passkeys: 2, Invitations: 1, UnlinkedMembers: 1}) {
		t.Errorf("effect %+v, want bob's session, his two passkeys, ada's member invitation and bob left without a way in", got)
	}
	link(t, s, bob.ID, oidc(t, s, "Corp", "https://corp.example", "aiyori"), "bob", 9)
	if got := Must(s.SSOOnlyEffect(ctx, now))(t); got.UnlinkedMembers != 0 {
		t.Errorf("a member with a link counted as left without a way in: %+v", got)
	}
	var ended []identity.Session
	var owners []uuid.UUID
	var revoked int
	err := inTx(t, s, func(ctx context.Context, tx Store) error {
		if err := tx.LockPasskeys(ctx); err != nil {
			return err
		}
		ended = Must(tx.EndPasskeySessionsOutside(ctx, now))(t)
		owners = Must(tx.DeletePasskeysOutside(ctx))(t)
		revoked = Must(tx.RevokeInvitesUnderSSOOnly(ctx, now))(t)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || ended[0].ID != bobs.ID || ended[0].UserID != bob.ID {
		t.Errorf("ended %+v, want bob's live session", ended)
	}
	if !slices.Equal(owners, []uuid.UUID{bob.ID, bob.ID}) || revoked != 1 {
		t.Errorf("deleted the passkeys of %v and revoked %d, want bob's two and 1", owners, revoked)
	}
	if Must(s.InviteByID(ctx, pending.ID))(t).RevokedAt == nil {
		t.Error("the member invitation stays")
	}
	for _, u := range []identity.User{ada, gus} {
		if got := Must(s.PasskeysOfUser(ctx, u.ID))(t); len(got) != 1 {
			t.Errorf("%s's passkeys %d, want kept", u.DisplayName, len(got))
		}
	}
	if got := Must(s.SSOOnlyEffect(ctx, now.Add(time.Minute)))(t); got != (emergency.Effect{}) {
		t.Errorf("effect afterwards %+v", got)
	}
}
