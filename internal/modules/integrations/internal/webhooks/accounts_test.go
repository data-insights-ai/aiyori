// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

const toolURL = "https://tool.example.org/aiyori"

func TestTheOwnerSetsTheirAccountsWebhookAndOnlyTheyChangeIt(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, created, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil || !created || issued.Secret == "" || issued.Kind != integrations.KindAccount || issued.Privileged {
		t.Fatalf("set: %+v %v %v", issued, created, err)
	}
	changed, created, err := h.Webhooks.SetAccountWebhook(owner, grok, "https://tool.example.org/v2", nil)
	if err != nil || created || changed.ID != issued.ID || changed.Secret != "" || changed.Integration.URL != "https://tool.example.org/v2" {
		t.Fatalf("change: %+v %v %v", changed, created, err)
	}

	admin, _ := h.Admin()
	_, _, err = h.Webhooks.SetAccountWebhook(admin, grok, toolURL, nil)
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an admin set a person's account's webhook: %v", err)
	}
	got, err := h.Webhooks.AccountWebhook(admin, grok)
	if err != nil || got.ID != issued.ID {
		t.Errorf("an admin reads it: %+v %v", got, err)
	}
	other, _ := h.Member()
	_, err = h.Webhooks.AccountWebhook(other, grok)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("another member reads it: %v", err)
	}
	err = h.Webhooks.DeleteAccountWebhook(other, grok)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("another member deletes it: %v", err)
	}
	err = h.Webhooks.DeleteAccountWebhook(admin, grok)
	if err != nil {
		t.Errorf("an admin deletes it: %v", err)
	}
	_, err = h.Webhooks.AccountWebhook(owner, grok)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("deleted but read: %v", err)
	}
	if h.ServiceAccounts[grok].Disabled || !h.Accounts[grok] {
		t.Error("deleting the webhook touched the account")
	}
}

func TestOnlyAnAdminSetsTheWorkspacesAccountsWebhookPrivileged(t *testing.T) {
	h := integrationstest.NewHarness(t)
	bot := h.ServiceAccount(nil)
	member, _ := h.Member()
	_, _, err := h.Webhooks.SetAccountWebhook(member, bot, toolURL, nil)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a member set the workspace's: %v", err)
	}
	admin, _ := h.Admin()
	issued, created, err := h.Webhooks.SetAccountWebhook(admin, bot, toolURL, nil)
	if err != nil || !created || !issued.Privileged {
		t.Fatalf("set: %+v %v %v", issued, created, err)
	}
	events := h.Store.Events()
	if len(events) != 2 || events[1].Type != integrations.AccountWebhookChanged || events[1].Topic != identity.AdminsTopic || events[1].AccountID != bot {
		t.Errorf("events %+v", events)
	}
}

// Adding and removing an account's webhook tell everyone signed in that
// its runtime may have changed (agent_runtime.changed on the directory,
// naming the account only), in the change's transaction; changing its URL
// does not.
func TestAWebhookAddedOrRemovedTellsEveryoneTheRuntimeChanged(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	runtimes := func() []integrations.Event {
		var out []integrations.Event
		for _, e := range h.Store.Events() {
			if e.Type == integrations.EventType(invocations.EventRuntimeChanged) {
				out = append(out, e)
			}
		}
		return out
	}
	_, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = h.Webhooks.SetAccountWebhook(owner, grok, "https://tool.example.org/v2", nil)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Webhooks.DeleteAccountWebhook(owner, grok)
	if err != nil {
		t.Fatal(err)
	}
	got := runtimes()
	if len(got) != 2 {
		t.Fatalf("told %+v, want the addition and the removal", got)
	}
	for _, e := range got {
		payload, err := e.Payload()
		if err != nil || e.Topic != identity.DirectoryTopic || e.UserID != grok ||
			string(payload) != `{"type":"agent_runtime.changed","userId":"`+grok.String()+`"}` {
			t.Errorf("event %+v: %s, %v", e, payload, err)
		}
	}
	_, _, err = h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Service.RemoveWebhooksOf(t.Context(), ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if got := runtimes(); len(got) != 4 || got[3].UserID != grok {
		t.Errorf("erasing the creator told %+v", got)
	}
}

func TestASecretRotatesAndTheOldOneStops(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	first, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.Webhooks.RotateAccountWebhookSecret(owner, grok)
	if err != nil || second.Secret == "" || second.Secret == first.Secret {
		t.Fatalf("rotate: %+v %v", second, err)
	}
	events := h.Store.Events()
	last := events[len(events)-1]
	if last.Type != integrations.AccountWebhookChanged || last.Topic != chat.UserTopic(ownerID) || last.AccountID != grok {
		t.Errorf("events %+v", events)
	}
}

func TestNoWebhookForADisabledAccountAnIntegrationsOrAPerson(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	u := h.ServiceAccounts[grok]
	u.Disabled = true
	h.ServiceAccounts[grok] = u
	_, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("disabled: %v", err)
	}

	admin, _ := h.Admin()
	c := h.Channel(owner, "ops", chat.KindPublic)
	in := h.Webhook(owner, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	h.ServiceAccounts[in.AccountID] = identity.User{ID: in.AccountID, Kind: identity.KindService}
	_, _, err = h.Webhooks.SetAccountWebhook(admin, in.AccountID, toolURL, nil)
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("an integration's account: %v", err)
	}
	_, _, err = h.Webhooks.SetAccountWebhook(admin, ownerID, toolURL, nil)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a person: %v", err)
	}
}

func TestAPersonsWebhookNeedsHTTPS(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	_, _, err := h.Webhooks.SetAccountWebhook(owner, grok, "http://10.0.0.5/hook", nil)
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("a private address: %v", err)
	}
}

func TestErasingTheCreatorDeletesTheAccountsWebhookAndLeavesTheAccount(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := h.Service.AccountWebhooksCreatedBy(t.Context(), ownerID)
	if err != nil || len(exported) != 1 || exported[0].ID != issued.ID || exported[0].URL != toolURL {
		t.Errorf("the export: %+v %v", exported, err)
	}
	err = h.Service.RemoveWebhooksOf(t.Context(), ownerID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Store.IntegrationByID(t.Context(), issued.ID)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the webhook stayed: %v", err)
	}
	if !h.Accounts[grok] || h.ServiceAccounts[grok].Disabled {
		t.Error("erasing the creator disabled the account")
	}
}

func TestAnAccountsWebhookNeverPauses(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Webhooks.CreatorDisabled(t.Context(), ownerID)
	if err != nil {
		t.Fatal(err)
	}
	n, err := h.Webhooks.PauseOrphaned(t.Context())
	if err != nil || n != 0 {
		t.Errorf("the round paused %d: %v", n, err)
	}
	got, err := h.Store.IntegrationByID(t.Context(), issued.ID)
	if err != nil || got.PausedAt != nil {
		t.Errorf("paused: %+v %v", got, err)
	}
}

// Where a person's account's messages go is set as a key is issued to it:
// not with an API key, so a tool of the owner's redirects nothing, and
// not once the workspace lets only admins create service accounts. The
// owner still reads and deletes it.
func TestAnAccountsWebhookChangesOnlyAsAKeyIsIssued(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	if _, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil); err != nil {
		t.Fatal(err)
	}
	withKey := identity.WithPrincipal(t.Context(), identity.Principal{
		UserID: ownerID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeIntegrationsWrite},
	})
	if _, _, err := h.Webhooks.SetAccountWebhook(withKey, grok, "https://elsewhere.example.org", nil); !errors.Is(err, identity.ErrSignInAgain) {
		t.Errorf("set with a key: %v", err)
	}
	if _, err := h.Webhooks.RotateAccountWebhookSecret(withKey, grok); !errors.Is(err, identity.ErrSignInAgain) {
		t.Errorf("rotated with a key: %v", err)
	}
	h.AdminsCreate = true
	if _, _, err := h.Webhooks.SetAccountWebhook(owner, grok, "https://elsewhere.example.org", nil); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("set while only admins create accounts: %v", err)
	}
	if _, err := h.Webhooks.RotateAccountWebhookSecret(owner, grok); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("rotated while only admins create accounts: %v", err)
	}
	if err := h.Webhooks.DeleteAccountWebhook(owner, grok); err != nil {
		t.Errorf("the owner deletes it: %v", err)
	}
}
