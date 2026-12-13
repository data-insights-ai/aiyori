// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// membersInvite lets members invite and returns a member's context.
func (h *harness) membersInvite(admin context.Context) context.Context {
	h.T.Helper()
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		h.T.Fatal(err)
	}
	return h.As(h.Member().Token)
}

// person stores an account for email as if it had been created some other
// way, leaving its invitations alone.
func (h *harness) person(email string) identity.User {
	h.T.Helper()
	handle := sha256.Sum256([]byte(email))
	u := identity.User{ID: uuid.New(), Kind: identity.KindPerson, Email: email, DisplayName: email, Role: identity.RoleMember, Handle: handle[:], CreatedAt: h.Now}
	if err := h.Store.InsertUser(context.Background(), u); err != nil {
		h.T.Fatal(err)
	}
	return u
}

func TestAMembersInvitationNeverRecoversAnAccountCreatedLater(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	bob := h.membersInvite(admin)
	early, err := h.Invitations.Invite(bob, "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	h.Advance(time.Minute)
	h.person("carol@example.org")
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(early.Link), "", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("the member's invitation took over the account: %v", err)
	}

	// The same at the end of a ceremony that began before the account existed.
	late, err := h.Invitations.Invite(bob, "dan@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(late.Link), "Mallory", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	h.person("dan@example.org")
	if _, _, err := h.Finish(start); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a ceremony for a new account joined an existing one: %v", err)
	}
}

func TestARecoveryNeedsAnIssuerWhoIsAdminNow(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	asAda := h.As(ada.Token)
	bob := h.MailedMember(asAda, "bob@example.org", "Bob")
	grace, err := h.Invitations.Invite(asAda, "grace@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	graceIn, _ := h.Register(grace.Link, "Grace")
	if _, err := h.Invitations.Invite(h.As(graceIn.Token), "bob@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(h.Mail.RecoveryLink(bob.User.ID)), "", "Phone")
	if err != nil || !start.Existing {
		t.Fatalf("an admin's recovery invitation: %+v, %v", start, err)
	}
	if _, err := h.Accounts.SetRole(asAda, graceIn.User.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Finish(start); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a recovery by a former admin: %v", err)
	}

	if _, err := h.Invitations.Invite(asAda, "bob@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	start, err = h.Accounts.BeginRegistration(context.Background(), h.Token(h.Mail.RecoveryLink(bob.User.ID)), "", "Phone")
	if err != nil {
		t.Fatal(err)
	}
	if signedIn, _, err := h.Finish(start); err != nil || signedIn.User.ID != bob.User.ID {
		t.Errorf("an admin's recovery: %+v, %v", signedIn.User, err)
	}
}

func TestAPendingInvitationIsNoMembersToReplace(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	bob := h.membersInvite(admin)
	first, err := h.Invitations.Invite(admin, "frank@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, pendingErr := h.Invitations.Invite(bob, "frank@example.org", identity.RoleMember)
	_, existingErr := h.Invitations.Invite(bob, "bob@example.org", identity.RoleMember)
	if !errors.Is(pendingErr, identity.ErrInvalidInput) || pendingErr.Error() != existingErr.Error() {
		t.Errorf("pending address: %v; existing account: %v; want the same refusal", pendingErr, existingErr)
	}
	// An admin replaces it; the old link no longer works.
	if _, err := h.Invitations.Invite(admin, "frank@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(first.Link), "Frank", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("the replaced invitation: %v", err)
	}
}
