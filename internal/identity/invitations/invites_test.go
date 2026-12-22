// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

func TestAnInvitationCannotPromiseARoleChange(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	h.Register(invite.Link, "Bob")

	if _, err := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleAdmin); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an admin invitation for a member: %v, want ErrInvalidInput", err)
	}
}

// A member's invitation shares the sign-on rules before it goes in, so it
// cannot commit while "SSO only" is turned on and stay pending; a guest's,
// which SSO only keeps, needs not.
func TestAMembersInvitationSharesTheSignOnRules(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	var calls []string
	h.Store.TraceLocks(func(call string) { calls = append(calls, call) })
	if _, err := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(calls, "ShareSignOnRules") {
		t.Errorf("calls %v, want ShareSignOnRules", calls)
	}
	if err := h.Store.UpdateSignOnRules(t.Context(), identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Invitations.Invite(h.As(admin.Token), "carol@example.org", identity.RoleMember); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a member invited under SSO only: %v, want ErrConflict", err)
	}
}

// A member who may invite invites members only: every other role, the
// compliance role among them, needs an admin, and an invitation an admin
// issued to such a role stops working once its issuer is no admin.
func TestOnlyAnAdminInvitesToARoleOtherThanMember(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(h.As(admin.Token), settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	member := h.Member()
	for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleGuest, identity.RoleCompliance} {
		if _, err := h.Invitations.Invite(h.As(member.Token), "x-"+string(role)+"@example.org", role); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("a member invited a %s: %v, want ErrForbidden", role, err)
		}
	}
	if _, err := h.Invitations.Invite(h.As(member.Token), "friend@example.org", identity.RoleMember); err != nil {
		t.Errorf("a member invites a member: %v", err)
	}
	if _, err := h.Invitations.Bootstrap(t.Context(), "officer@example.org", identity.RoleCompliance); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("the operator invited a compliance officer: %v", err)
	}
	for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleGuest, identity.RoleCompliance} {
		if !(identity.Invite{Role: role}).NeedsAdmin() {
			t.Errorf("an invitation to %s works without an admin issuer", role)
		}
	}
}

// Under "SSO only" a member who may invite hears one refusal for every
// address, so it tells nothing about who has an account.
func TestUnderSSOOnlyAMemberLearnsNothingAboutAccounts(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(h.As(admin.Token), settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	member := h.Member()
	carol, _ := h.Invitations.Bootstrap(t.Context(), "carol@example.org", identity.RoleMember)
	h.Register(carol.Link, "Carol")
	if err := h.Store.UpdateSignOnRules(t.Context(), identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	_, existing := h.Invitations.Invite(h.As(member.Token), "carol@example.org", identity.RoleMember)
	_, unknown := h.Invitations.Invite(h.As(member.Token), "dan@example.org", identity.RoleMember)
	if existing == nil || unknown == nil || existing.Error() != unknown.Error() {
		t.Errorf("an address with an account: %v; one without: %v; want the same refusal", existing, unknown)
	}
}

// Where everyone may invite, a member has a day's worth of invitations,
// so nobody mails links to addresses without end; an admin has no limit.
func TestAMemberInvitesOnlySoManyPeopleADay(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(h.As(admin.Token), settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	limited := invitations.New(h.Service, h.Store, invitations.WithMemberLimit(identitytest.NewBudget(2)))
	rows := func(who string) []invitations.InviteRequest {
		out := make([]invitations.InviteRequest, 3)
		for i := range out {
			out[i] = invitations.InviteRequest{Email: fmt.Sprintf("%s-%d@example.org", who, i), Role: identity.RoleMember, Mail: true}
		}
		return out
	}
	got, err := limited.Invites(h.As(h.Member().Token), rows("member"))
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Err != nil || got[1].Err != nil || !errors.Is(got[2].Err, identity.ErrRateLimited) {
		t.Errorf("a member's three invitations: %v, %v, %v; want the third ErrRateLimited", got[0].Err, got[1].Err, got[2].Err)
	}
	got, err = limited.Invites(h.As(admin.Token), rows("admin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range got {
		if row.Err != nil {
			t.Errorf("an admin's invitation of %s: %v", row.Email, row.Err)
		}
	}
}

// Whoever is demoted or disabled while their invitation is issued issues
// none: their pending ones are revoked already, so it would be good again
// once the rights return.
func TestAnInvitationIsRefusedOnceItsIssuerLostTheRight(t *testing.T) {
	for name, change := range map[string]func(*identitytest.Stack, identity.User) error{
		"demoted": func(h *identitytest.Stack, u identity.User) error {
			return h.Store.SetUserRole(t.Context(), u.ID, identity.RoleMember)
		},
		"disabled": func(h *identitytest.Stack, u identity.User) error {
			return h.Store.SetUserDisabled(t.Context(), u.ID, &h.Now)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := identitytest.NewStack(t)
			h.Admin()
			bob := h.Admin()
			asBob := h.As(bob.Token) // read before the change
			if err := change(h, bob.User); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Invitations.Invite(asBob, "carol@example.org", identity.RoleMember); !errors.Is(err, identity.ErrForbidden) {
				t.Errorf("invited: %v, want ErrForbidden", err)
			}
		})
	}
}
