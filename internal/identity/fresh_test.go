// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// Creating an API key, changing a role, inviting an admin or a compliance
// account, naming the emergency accounts, linking a sign-on and changing
// how people sign on need a session signed in within
// identity.FreshSession, so a session left open on a shared computer
// cannot mint a key or let someone in.
func TestCredentialAndAccessChangesNeedAFreshSignIn(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	bob := h.member()
	asAda, asBob := h.as(ada.Token), h.as(bob.Token)
	bot, err := h.serviceAccounts.CreateServiceAccount(asAda, serviceaccounts.NewServiceAccount{DisplayName: "Deploy bot", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	key := identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityRead}}
	if _, err := h.keys.CreateMyAPIKey(asBob, key); err != nil {
		t.Fatalf("a fresh session creating a key: %v", err)
	}
	h.advance(identity.FreshSession + time.Minute)
	signOn, scim := signon.New(h.service, h.store), provisioning.New(h.service, h.store)
	provider := uuid.New()
	for name, change := range map[string]func() error{
		"create a key":                       func() error { _, err := h.keys.CreateMyAPIKey(asBob, key); return err },
		"create a service account key":       func() error { _, err := h.serviceAccounts.CreateServiceAccountKey(asAda, bot.ID, key); return err },
		"change a service account.s webhook": func() error { return h.serviceAccounts.MayChangeWebhook(asAda, bot.ID) },
		"change a role":                      func() error { _, err := h.accounts.SetRole(asAda, bob.User.ID, identity.RoleAdmin); return err },
		"add a provider":                     func() error { _, err := signOn.CreateSignOnProvider(asAda, signon.SignOnProviderChange{}); return err },
		"change a provider": func() error {
			_, err := signOn.UpdateSignOnProvider(asAda, provider, signon.SignOnProviderChange{})
			return err
		},
		"change the sign-on rules": func() error { _, err := signOn.UpdateSignOnRules(asAda, identity.SignOnRules{}); return err },
		"connect provisioning":     func() error { _, err := scim.Connect(asAda, provider); return err },
		"rotate the SCIM token":    func() error { _, err := scim.RotateToken(asAda, provider); return err },
		"adopt an account":         func() error { _, err := scim.Adopt(asAda, provider, bob.User.ID, "bob"); return err },
		"invite an admin": func() error {
			_, err := h.invitations.Invite(asAda, "grace@example.org", identity.RoleAdmin)
			return err
		},
		"invite a compliance account": func() error {
			_, err := h.invitations.Invite(asAda, "carol@example.org", identity.RoleCompliance)
			return err
		},
		"name the emergency accounts": func() error {
			_, err := emergency.New(h.service, h.store).Set(asAda, []uuid.UUID{ada.User.ID})
			return err
		},
		"link a sign-on": func() error { _, err := signOn.StartSignOnLink(asBob, nil, provider); return err },
	} {
		if err := change(); !errors.Is(err, identity.ErrSignInAgain) {
			t.Errorf("%s from an old session: %v, want ErrSignInAgain", name, err)
		}
	}
	// Signing in again (here with a passkey the operator let her add) makes
	// it fresh.
	invite, err := h.invitations.Bootstrap(t.Context(), "admin@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := h.register(invite.Link, "")
	if _, err := h.serviceAccounts.CreateServiceAccountKey(h.as(again.Token), bot.ID, key); err != nil {
		t.Errorf("a key from a new sign-in: %v", err)
	}
}

// A new passkey and a new API key write a notice to their owner in the
// change's transaction, with the event the delivery worker hears.
func TestANewCredentialIsToldToItsOwner(t *testing.T) {
	h := newHarness(t)
	h.admin()
	bob := h.member()
	if _, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityRead}}); err != nil {
		t.Fatal(err)
	}
	want := []identity.Notice{
		{UserID: bob.User.ID, Kind: identity.NoticePasskeyAdded, Name: "Laptop"},
		{UserID: bob.User.ID, Kind: identity.NoticeAPIKeyCreated, Name: "CI"},
	}
	got := h.store.Notices(bob.User.ID)
	if len(got) != len(want) || !slices.Contains(got, want[0]) || !slices.Contains(got, want[1]) {
		t.Errorf("notices %+v, want %+v", got, want)
	}
	if !slices.Contains(h.store.Events(), identity.NoticeEvent(bob.User.ID)) {
		t.Error("no event for the worker")
	}
}

// Without a mail server no notice is written, and each one the person
// would have got is audited.
func TestANoticeNoServerSendsIsAudited(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	h.service.SetAccountMail(nil)
	h.admin()
	bob := h.member()
	if _, err := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityRead}}); err != nil {
		t.Fatal(err)
	}
	if got := h.store.Notices(bob.User.ID); len(got) != 0 {
		t.Errorf("notices %+v without mail", got)
	}
	var kinds []string
	for _, e := range log.Entries() {
		if e.Action == audit.AccountMailFailed && e.Target == identity.UserTarget(bob.User.ID) && e.Details["reason"] == "no_mail_server" {
			kinds = append(kinds, e.Details["mail"])
		}
	}
	if !slices.Equal(kinds, []string{"passkey_added", "api_key_created"}) {
		t.Errorf("audited %v, want the passkey's and the key's notice", kinds)
	}
}
