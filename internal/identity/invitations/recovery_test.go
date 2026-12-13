// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// An admin's recovery mails its link to the account's address and hands
// the admin none, so the admin cannot add a passkey and read the person's
// private channels; the link works for the person.
func TestAnAdminCannotObtainARecoveryLink(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	bob := h.MailedMember(asAda, "bob@example.org", "Bob")
	one, err := h.Invitations.Invite(asAda, "bob@example.org", identity.RoleMember)
	if err != nil || one.Link != "" || !one.Mailed {
		t.Fatalf("a recovery %+v, %v; want it mailed without a link", one, err)
	}
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember}})
	if err != nil || rows[0].Err != nil || rows[0].Issued.Link != "" || !rows[0].Issued.Mailed {
		t.Fatalf("a recovery among many %+v, %v; want it mailed without a link", rows, err)
	}
	link := h.Mail.RecoveryLink(bob.User.ID)
	if link == "" {
		t.Fatal("no recovery link went to Bob")
	}
	if signedIn, _ := h.Register(link, ""); signedIn.User.ID != bob.User.ID {
		t.Errorf("the mailed link signed in %v, want Bob", signedIn.User.ID)
	}
}

// An admin recovers an account only when the person confirmed its address
// by redeeming a mailed link. An account from a link the admin handed over
// could be at a mailbox the admin chose: only the operator recovers it, and
// a guest's, an import's and a sign-on's alike. Redeeming a mailed link
// confirms the address; a link shown to the admin does not.
func TestOnlyAMailedInvitationConfirmsAnAddress(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	handed, err := h.Invitations.Invite(asAda, "mallory@admin.example", identity.RoleMember)
	if err != nil || handed.Mailed || handed.Link == "" {
		t.Fatalf("a handed-over invitation %+v, %v", handed, err)
	}
	victim, _ := h.Register(handed.Link, "Vic")
	if _, err := h.Invitations.Invite(asAda, "mallory@admin.example", identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an admin recovered an account from a link they held: %v, want only the operator", err)
	}
	if link := h.Mail.RecoveryLink(victim.User.ID); link != "" {
		t.Errorf("the refused recovery mailed %q", link)
	}
	carol := h.MailedMember(asAda, "carol@example.org", "Carol")
	if issued, err := h.Invitations.Invite(asAda, "carol@example.org", identity.RoleMember); err != nil || !issued.Mailed {
		t.Errorf("a recovery of a confirmed address: %+v, %v", issued, err)
	}
	if h.Mail.RecoveryLink(carol.User.ID) == "" {
		t.Error("Carol got no recovery link")
	}
	// Without a mail server a link asked to go by mail is returned, and
	// confirms nothing.
	h.Service.SetAccountMail(nil)
	rows, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "dan@example.org", Role: identity.RoleMember, Mail: true}})
	if err != nil || rows[0].Err != nil || rows[0].Issued.Mailed || rows[0].Issued.Link == "" {
		t.Errorf("mail asked without a mail server: %+v, %v", rows, err)
	}
}

// An admin's account, a compliance account and one an identity provider
// manages are recovered only by the operator, who gets the link.
func TestOnlyTheOperatorRecoversWhatAnAdminMayNot(t *testing.T) {
	h := identitytest.NewStack(t)
	ada := h.Admin()
	asAda := h.As(ada.Token)
	compliance, err := h.Invitations.Invite(asAda, "carol@example.org", identity.RoleCompliance)
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := h.Register(compliance.Link, "Carol")
	bob := h.Member()
	if err := h.Store.InsertManagedAccount(t.Context(), identity.Managed{UserID: bob.User.ID, ProviderID: uuid.New(), ExternalID: "bob"}); err != nil {
		t.Fatal(err)
	}
	grace, err := h.Invitations.Invite(asAda, "grace@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	h.Register(grace.Link, "Grace")
	for _, c := range []struct {
		email string
		role  identity.Role
	}{{"admin@example.org", identity.RoleAdmin}, {"carol@example.org", identity.RoleCompliance}, {"bob@example.org", identity.RoleMember}} {
		if _, err := h.Invitations.Invite(asAda, c.email, c.role); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("an admin recovered %s: %v, want ErrInvalidInput", c.email, err)
		}
		issued, err := h.Invitations.Bootstrap(context.Background(), c.email, c.role)
		if err != nil || issued.Link == "" {
			t.Errorf("the operator recovering %s: %+v, %v", c.email, issued, err)
		}
	}
	if link := h.Mail.RecoveryLink(carol.User.ID); link != "" {
		t.Errorf("a refused recovery mailed %q", link)
	}
	if _, err := h.Invitations.Bootstrap(context.Background(), "dora@example.org", identity.RoleCompliance); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("the operator created a compliance account: %v, want ErrInvalidInput", err)
	}
}

// Without a mail server nobody but the operator recovers an account, and a
// mail that fails is the admin's error, with no link either.
func TestARecoveryNeedsTheMailToGo(t *testing.T) {
	h := identitytest.NewStack(t)
	asAda := h.As(h.Admin().Token)
	h.MailedMember(asAda, "bob@example.org", "Bob")
	h.Mail.Fails = true
	if issued, err := h.Invitations.Invite(asAda, "bob@example.org", identity.RoleMember); !errors.Is(err, identity.ErrConflict) || issued.Link != "" {
		t.Errorf("a recovery whose mail failed: %+v, %v; want ErrConflict", issued, err)
	}
	h.Service.SetAccountMail(nil)
	if _, err := h.Invitations.Invite(asAda, "bob@example.org", identity.RoleMember); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a recovery without mail: %v, want ErrConflict", err)
	}
	if _, err := h.Invitations.Invite(asAda, "new@example.org", identity.RoleMember); err != nil {
		t.Errorf("an invitation of a new address without mail: %v", err)
	}
}
