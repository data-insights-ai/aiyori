// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
)

// recoverableByAdmin is whether an admin's recovery of the account at
// address goes, after the provider and its connection are gone.
func (h *harness) recoverableByAdmin(t *testing.T, u identity.User, address string) bool {
	t.Helper()
	if stored, err := h.Store.UserByID(t.Context(), u.ID); err == nil && stored.Disabled {
		if _, err := h.Accounts.EnableUser(h.admin, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.Invitations.Invite(h.admin, address, identity.RoleMember)
	if err != nil && (!errors.Is(err, identity.ErrInvalidInput) || !strings.Contains(err.Error(), "only the operator")) {
		t.Fatalf("recovery of %s: %v", address, err)
	}
	return err == nil
}

// An admin holds the connection's token, so a provider could create an
// account at the admin's own mailbox; the person signs in through the
// provider, the admin deletes it and asks for a recovery. Nobody
// confirmed the address by mail, so only the operator recovers it.
func TestAnAddressAProviderCreatedIsNeverAnAdminsWayIn(t *testing.T) {
	h := newHarness(t)
	victim := h.create(provisioning.Account{ExternalID: "00u9", Email: "mallory@admin.example", DisplayName: "Vic", Active: true})
	if err := h.signOns.DeleteSignOnProvider(h.admin, h.provider.ID); err != nil {
		t.Fatal(err)
	}
	if h.recoverableByAdmin(t, victim.User, "mallory@admin.example") {
		t.Error("an admin recovered an account a provider created")
	}
	if link := h.Mail.RecoveryLink(victim.User.ID); link != "" {
		t.Errorf("the recovery went to %q", link)
	}
}

// An admin holds the connection's token, so a provider's change of an
// address could point it at the admin's own mailbox. The change clears
// the address's confirmation: the replaced address is told, and no admin
// recovers the account to the new one, not even after the provider and
// its connection are gone; a confirmed address no provider changed is
// recovered as before.
func TestAProvidersAddressIsNeverAnAdminsWayIntoTheAccount(t *testing.T) {
	h := newHarness(t)
	bob := h.MailedMember(h.admin, "bob@example.org", "Bob")
	if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u2"); err != nil {
		t.Fatal(err)
	}
	moved := provisioning.Account{ExternalID: "00u2", Email: "mallory@admin.example", DisplayName: "Bob", Active: true}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, moved); err != nil {
		t.Fatal(err)
	}
	replaced := identity.Notice{UserID: bob.User.ID, Kind: identity.NoticeAddressChanged, Previous: "bob@example.org"}
	if got := h.Store.Notices(bob.User.ID); !slices.Contains(got, replaced) {
		t.Errorf("notices %+v, want one to the replaced address", got)
	}
	if err := h.signOns.DeleteSignOnProvider(h.admin, h.provider.ID); err != nil {
		t.Fatal(err)
	}
	if h.recoverableByAdmin(t, bob.User, "mallory@admin.example") {
		t.Error("an admin recovered the account to the provider's address")
	}
	if link := h.Mail.RecoveryLink(bob.User.ID); link != "" {
		t.Errorf("the recovery went to %q", link)
	}
	carolIn := h.MailedMember(h.admin, "carol@example.org", "Carol")
	if issued, err := h.Invitations.Invite(h.admin, "carol@example.org", identity.RoleMember); err != nil || !issued.Mailed {
		t.Errorf("a recovery of an address confirmed by mail: %+v, %v", issued, err)
	}
	if h.Mail.RecoveryLink(carolIn.User.ID) == "" {
		t.Error("Carol got no recovery link")
	}
}

// A provider that changes the address and disables the account in one
// step writes the notice to the old address all the same, in the same
// transaction; without a mail server it is audited instead.
func TestAReplacedAddressIsToldOrAudited(t *testing.T) {
	h := newHarness(t)
	p := h.create(dana)
	gone := provisioning.Account{ExternalID: "00u1", Email: "dana.new@example.org", DisplayName: "Dana Doe", Active: false}
	if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, gone); err != nil {
		t.Fatal(err)
	}
	replaced := identity.Notice{UserID: p.User.ID, Kind: identity.NoticeAddressChanged, Previous: "dana@example.org"}
	if got := h.Store.Notices(p.User.ID); !slices.Equal(got, []identity.Notice{replaced}) {
		t.Errorf("notices %+v, want one to the replaced address", got)
	}
	h.Service.SetAccountMail(nil)
	again := gone
	again.Email = "dana.third@example.org"
	if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, again); err != nil {
		t.Fatal(err)
	}
	e := h.entry(audit.AccountMailFailed)
	if e.Target != identity.UserTarget(p.User.ID) || e.Details["reason"] != "no_mail_server" || e.Details["mail"] != "address_changed" {
		t.Errorf("audit %+v, want the notice no server sends", e)
	}
	if got := h.Store.Notices(p.User.ID); len(got) != 1 {
		t.Errorf("notices %+v, want no new one without mail", got)
	}
}

// A recovery in flight when a provider changes the address does not
// finish: its link went to the old address, so redeeming it confirms
// neither that address (no longer the account's) nor the new one.
func TestARecoveryInFlightDoesNotConfirmTheAddressAProviderSetMeanwhile(t *testing.T) {
	h := newHarness(t)
	bob := h.MailedMember(h.admin, "bob@example.org", "Bob")
	if _, err := h.Invitations.Invite(h.admin, "bob@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(t.Context(), h.Token(h.Mail.RecoveryLink(bob.User.ID)), "Bob", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.scim.Adopt(h.admin, h.provider.ID, bob.User.ID, "00u2"); err != nil {
		t.Fatal(err)
	}
	moved := provisioning.Account{ExternalID: "00u2", Email: "mallory@admin.example", DisplayName: "Bob", Active: true}
	if _, err := h.scim.UpdateUser(h.asConn, bob.User.ID, moved); err != nil {
		t.Fatal(err)
	}
	_, _, err = h.Finish(start)
	if !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("the recovery finished: %v, want ErrInviteInvalid", err)
	}
	confirmed, err := h.Store.EmailConfirmed(t.Context(), bob.User.ID)
	if err != nil || confirmed {
		t.Errorf("the provider's address is confirmed: %v, %v", confirmed, err)
	}
}

// A provider's token does not move the address of an admin's or a
// compliance account, where their security notices go; every other change
// of the account still goes through.
func TestAProviderNeverMovesAnAdminsAddress(t *testing.T) {
	for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleCompliance} {
		h := newHarness(t)
		p := h.create(dana)
		if _, err := h.Accounts.SetRole(h.admin, p.User.ID, role); err != nil {
			t.Fatal(err)
		}
		moved := dana
		moved.Email = "mallory@admin.example"
		if _, err := h.scim.UpdateUser(h.asConn, p.User.ID, moved); !errors.Is(err, identity.ErrConflict) {
			t.Errorf("%s: the address moved: %v", role, err)
		}
		if u, err := h.Store.UserByID(t.Context(), p.User.ID); err != nil || u.Email != p.User.Email {
			t.Errorf("%s: address %q, %v; want %q", role, u.Email, err, p.User.Email)
		}
		renamed := dana
		renamed.DisplayName, renamed.Active = "Dana D.", false
		got, err := h.scim.UpdateUser(h.asConn, p.User.ID, renamed)
		if err != nil || got.User.DisplayName != "Dana D." || got.Active() {
			t.Errorf("%s: another change: %+v, %v", role, got.User, err)
		}
	}
}
