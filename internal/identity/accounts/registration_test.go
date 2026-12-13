// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

func TestTheFirstAdminJoinsThroughABootstrapInvitation(t *testing.T) {
	h := newHarness(t)
	signedIn := h.Admin()

	if signedIn.User.Email != "admin@example.org" || signedIn.User.Role != identity.RoleAdmin {
		t.Errorf("account %+v, want admin@example.org as admin", signedIn.User)
	}
	me, err := h.Service.Me(h.As(signedIn.Token))
	if err != nil || me.DisplayName != "Ada Admin" {
		t.Errorf("Me = %+v, %v", me, err)
	}
	if signedIn.ExpiresAt != h.Now.Add(30*24*time.Hour) {
		t.Errorf("session ends %v, want 30 days later", signedIn.ExpiresAt)
	}
	// The directory lists the new person, and chat joins them to the
	// default channels.
	// The passkey's notice is the delivery worker's alone (ServerTopic).
	events := slices.DeleteFunc(h.Store.Events(), func(e identity.Event) bool { return e.Type == identity.NoticeCreated })
	if len(events) != 1 || events[0] != (identity.Event{Type: identity.AccountCreated, Topic: identity.DirectoryTopic, UserID: signedIn.User.ID}) {
		t.Errorf("events %+v", events)
	}
}

func TestAnInvitationWorksOnce(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	invite, err := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	h.Register(invite.Link, "Bob")

	_, err = h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Mallory", "Laptop")
	if !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("second use: %v, want ErrInviteInvalid", err)
	}
}

func TestAnInvitationExpires(t *testing.T) {
	h := newHarness(t)
	invite, err := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	h.Advance(24 * time.Hour)
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("after 24 hours: %v, want ErrInviteInvalid", err)
	}
}

func TestAnUnknownTokenIsAnInvalidInvitation(t *testing.T) {
	h := newHarness(t)
	if _, err := h.Accounts.BeginRegistration(context.Background(), "made-up", "Eve", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("got %v, want ErrInviteInvalid", err)
	}
}

func TestOnlyAdminsInvite(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	invite, err := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := h.Register(invite.Link, "Bob")

	if _, err := h.Invitations.Invite(h.As(bob.Token), "carol@example.org", identity.RoleAdmin); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member invites: %v, want ErrForbidden", err)
	}
	if _, err := h.Invitations.Invite(context.Background(), "carol@example.org", identity.RoleMember); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous invites: %v, want ErrUnauthenticated", err)
	}
}

func TestInvitationsCheckTheirInput(t *testing.T) {
	h := newHarness(t)
	ctx := h.As(h.Admin().Token)
	for _, c := range []struct {
		email string
		role  identity.Role
	}{{"not an address", identity.RoleMember}, {"Bob <bob@example.org>", identity.RoleMember}, {"bob@example.org", "owner"}} {
		if _, err := h.Invitations.Invite(ctx, c.email, c.role); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("Invite(%q, %q) = %v, want ErrInvalidInput", c.email, c.role, err)
		}
	}
}

// The operator recovers an admin (aiyori invite), whose link it prints;
// the admin is told of the new passkey.
func TestAnInvitationForAnExistingAccountAddsAPasskey(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	again, err := h.Invitations.Bootstrap(context.Background(), "admin@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(again.Link), "ignored", "Laptop")
	if err != nil || !start.Existing {
		t.Fatalf("start %+v, %v; want an existing account", start, err)
	}
	// The account is locked as a sign-on claiming it locks it.
	var locks []string
	h.Store.TraceLocks(func(call string) { locks = append(locks, call) })
	signedIn, _ := h.Register(again.Link, "ignored")
	if !slices.Contains(locks, "LockUser") {
		t.Errorf("locks %v, want the account's", locks)
	}

	if signedIn.User.ID != admin.User.ID || signedIn.User.Role != identity.RoleAdmin || signedIn.User.DisplayName != "Ada Admin" {
		t.Errorf("recovered account %+v, want the admin unchanged", signedIn.User)
	}
	passkeys, _ := h.Store.PasskeysOfUser(context.Background(), admin.User.ID)
	if len(passkeys) != 2 {
		t.Errorf("%d passkeys, want 2", len(passkeys))
	}
	added := identity.Notice{UserID: admin.User.ID, Kind: identity.NoticePasskeyAdded, Name: "Laptop"}
	if got := h.Store.Notices(admin.User.ID); len(got) != 2 || !slices.Contains(got, added) {
		t.Errorf("notices %+v, want one of the new passkey", got)
	}
}

func TestAFailedRegistrationLeavesNothingBehind(t *testing.T) {
	h := newHarness(t)
	invite, err := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	wrong := identitytest.Answer{Challenge: "replayed", CredentialID: []byte{9}, Handle: identitytest.Handle(start.Options)}
	if _, err := h.Accounts.FinishRegistration(context.Background(), start.CeremonyID, wrong.Encode(), "Firefox"); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Fatalf("wrong challenge: %v, want ErrCeremonyFailed", err)
	}
	if users, _ := h.Store.ListUsers(context.Background()); len(users) != 0 {
		t.Errorf("accounts %v after a failed registration", users)
	}
	h.Register(invite.Link, "Bob") // the invitation is still usable
}

func TestARegistrationMustFinishInTime(t *testing.T) {
	h := newHarness(t)
	invite, err := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	h.Ceremonies.Expire()
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte{1}, Handle: identitytest.Handle(start.Options)}
	if _, err := h.Accounts.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), ""); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("expired ceremony: %v, want ErrCeremonyFailed", err)
	}
}
func TestAPasskeyNameIsCheckedBeforeThePasskeyExists(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "   "); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("blank passkey name: %v, want ErrInvalidInput", err)
	}
}

func TestAnInvitationRefusesANameWithHiddenCharacters(t *testing.T) {
	h := newHarness(t)
	invite, err := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob\u202e", "Laptop"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("display name: %v", err)
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Bob", "Lap\u200btop"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("passkey name: %v", err)
	}
}
