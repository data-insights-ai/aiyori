// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// secondAdmin invites and registers Grace as an admin.
func (h *harness) secondAdmin(admin context.Context) identity.SignedIn {
	h.T.Helper()
	invite, err := h.Invitations.Invite(admin, "grace@example.org", identity.RoleAdmin)
	if err != nil {
		h.T.Fatal(err)
	}
	grace, _ := h.Register(invite.Link, "Grace")
	return grace
}

func (h *harness) storeRole(id uuid.UUID, role identity.Role) {
	h.T.Helper()
	if err := h.Store.SetUserRole(context.Background(), id, role); err != nil {
		h.T.Fatal(err)
	}
}

func TestANewAccountNeedsAnIssuerWhoCouldIssueTheInvitationStill(t *testing.T) {
	h := newHarness(t)
	grace := h.secondAdmin(h.As(h.Admin().Token))
	asGrace := h.As(grace.Token)
	// The store demotes Grace without the service's revocations: the check
	// at use stands on its own.
	early, err := h.Invitations.Invite(asGrace, "henry@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	h.storeRole(grace.User.ID, identity.RoleMember)
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(early.Link), "Henry", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a former admin's admin invitation at the start: %v", err)
	}

	h.storeRole(grace.User.ID, identity.RoleAdmin)
	late, err := h.Invitations.Invite(asGrace, "ivy@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(late.Link), "Ivy", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	h.storeRole(grace.User.ID, identity.RoleMember)
	if _, _, err := h.Finish(start); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a former admin's admin invitation at the end: %v", err)
	}
}

func TestAMembersInvitationNeedsAnEnabledIssuerOnly(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	grace := h.secondAdmin(admin)
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	jack, err := h.Invitations.Invite(h.As(grace.Token), "jack@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	kim, err := h.Invitations.Invite(h.As(grace.Token), "kim@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	// Anyone may invite members here, so a former admin's invitation holds.
	h.storeRole(grace.User.ID, identity.RoleMember)
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(jack.Link), "Jack", "Laptop"); err != nil {
		t.Errorf("a member invitation from a former admin: %v", err)
	}
	if err := h.Store.SetUserDisabled(context.Background(), grace.User.ID, new(h.Now)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(kim.Link), "Kim", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a disabled issuer's invitation: %v", err)
	}
}

func TestDemotingOrDisablingRevokesTheInvitationsIssued(t *testing.T) {
	h := newHarness(t)
	asAda := h.As(h.Admin().Token)
	grace := h.secondAdmin(asAda)
	revoked := func(what string, issued invitations.IssuedInvite) {
		t.Helper()
		stored, err := h.Store.InviteByID(context.Background(), issued.Invite.ID)
		if err != nil || stored.RevokedAt == nil {
			t.Errorf("%s: the invitation stays pending: %+v, %v", what, stored, err)
		}
	}
	before, err := h.Invitations.Invite(h.As(grace.Token), "lee@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.SetRole(asAda, grace.User.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	revoked("demoted", before)

	if _, err := h.Accounts.SetRole(asAda, grace.User.ID, identity.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	again, err := h.Invitations.Invite(h.As(grace.Token), "lee@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.DisableUser(asAda, grace.User.ID); err != nil {
		t.Fatal(err)
	}
	revoked("disabled", again)
}

func TestOnlyAPersonHasARoleToChange(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	asAda := h.As(ada.Token)
	bot, err := h.ServiceAccounts.CreateServiceAccount(asAda, serviceaccounts.NewServiceAccount{DisplayName: "Deploy bot", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	helper, err := h.ServiceAccounts.CreateAssistantAccount(asAda, serviceaccounts.NewAssistantAccount{
		ID: uuid.New(), DisplayName: "Helper", Initials: "HE", CreatedBy: ada.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{bot.ID, helper.ID} {
		if _, err := h.Accounts.SetRole(asAda, id, identity.RoleAdmin); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("made %v an admin: %v", id, err)
		}
	}
}

func TestOnlyAdminsInvitingStopsTheMembersPendingInvitations(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	bob := h.membersInvite(admin)
	revoked, err := h.Invitations.Invite(bob, "mia@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoAdmins)}); err != nil {
		t.Fatal(err)
	}
	if stored, err := h.Store.InviteByID(context.Background(), revoked.Invite.ID); err != nil || stored.RevokedAt == nil {
		t.Errorf("the member's invitation stays pending: %+v, %v", stored, err)
	}

	// The check at use stands on its own: the store tightens the rule
	// without the service's revocation.
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	pending, err := h.Invitations.Invite(bob, "noah@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := h.Store.Workspace(context.Background())
	w.Invitations = identity.WhoAdmins
	if err := h.Store.UpdateWorkspace(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(pending.Link), "Noah", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a member's invitation after only admins invite: %v", err)
	}
}

func TestAnAdminsOwnInvitationsSurviveOnlyAdminsInviting(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	own, err := h.Invitations.Invite(admin, "olga@example.org", identity.RoleMember)
	if err != nil || own.Invite.AdminOnly {
		t.Fatalf("an admin's member invitation: %+v, %v", own.Invite, err)
	}
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{Invitations: new(identity.WhoAdmins)}); err != nil {
		t.Fatal(err)
	}
	if stored, err := h.Store.InviteByID(context.Background(), own.Invite.ID); err != nil || stored.RevokedAt != nil {
		t.Errorf("the admin's invitation was revoked: %+v, %v", stored, err)
	}
}
