// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// grokKey stands for the key a Grok Bot routine's webhook expects.
const grokKey = "routine-key"

// reachTool posts a direct message to the tool's account, so its webhook
// has one delivery due.
func reachTool(h *integrationstest.Harness, account uuid.UUID) {
	h.T.Helper()
	alice, _ := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{account})
	if err != nil {
		h.T.Fatal(err)
	}
	h.Posted(h.Post(alice, dm.ID, "run the routine"))
}

// A token is sealed in the store, sent as Authorization beside the
// signature, and found in no delivery log and no audit entry.
func TestAnAccountsBearerTokenIsSealedAndSentBesideTheSignature(t *testing.T) {
	var log audittest.Recorder
	h := integrationstest.NewHarness(t, integrations.WithAudit(&log))
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, new("Bearer "+grokKey))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := h.Store.IntegrationByID(t.Context(), issued.ID)
	if err != nil || stored.Bearer == nil || bytes.Contains(stored.Bearer, []byte(grokKey)) {
		t.Fatalf("stored %q, %v; want it sealed", stored.Bearer, err)
	}

	reachTool(h, grok)
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	r := reqs[0]
	if r.Headers["Authorization"] != "Bearer "+grokKey || r.Headers[egress.HeaderSignature] == "" || r.Headers[egress.HeaderDelivery] == "" {
		t.Errorf("headers %v", r.Headers)
	}
	page, err := h.Webhooks.AccountWebhookDeliveries(owner, grok, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 || strings.Contains(fmt.Sprintf("%+v", page.Items), grokKey) {
		t.Errorf("the delivery log %+v, %v", page.Items, err)
	}
	entries := log.Entries()
	if len(entries) != 1 || entries[0].Action != audit.WebhookCreated || entries[0].Details["bearer"] != "set" ||
		strings.Contains(fmt.Sprintf("%+v", entries), grokKey) {
		t.Errorf("audit %+v", entries)
	}
}

// A token is bound to its URL: a new URL needs it again or its removal,
// the same URL keeps it, and every outcome is audited without the token.
func TestANewURLTakesTheBearerTokenOnlyWhenGivenAgain(t *testing.T) {
	var log audittest.Recorder
	h := integrationstest.NewHarness(t, integrations.WithAudit(&log))
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	_, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, new(grokKey))
	if err != nil {
		t.Fatal(err)
	}
	const elsewhere = "https://elsewhere.example.org/hook"
	_, _, err = h.Webhooks.SetAccountWebhook(owner, grok, elsewhere, nil)
	if !errors.Is(err, integrations.ErrInvalidInput) || !strings.Contains(err.Error(), "bearerToken") {
		t.Errorf("a new URL without the token: %v", err)
	}
	got, _ := h.Webhooks.AccountWebhook(owner, grok)
	if got.URL != toolURL || got.Bearer == nil {
		t.Errorf("the refused change changed it: %+v", got)
	}
	kept, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil || kept.Bearer == nil {
		t.Errorf("the same URL dropped the token: %+v, %v", kept, err)
	}
	moved, _, err := h.Webhooks.SetAccountWebhook(owner, grok, elsewhere, new("other-key"))
	if err != nil || moved.Bearer == nil {
		t.Fatalf("a new URL with a new token: %+v, %v", moved, err)
	}
	removed, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, new(""))
	if err != nil || removed.Bearer != nil {
		t.Errorf("a new URL removing the token: %+v, %v", removed, err)
	}
	var outcomes []string
	for _, e := range log.Entries() {
		outcomes = append(outcomes, e.Details["bearer"])
	}
	audited := strings.Join(outcomes, ",")
	if audited != "set,,set,removed" {
		t.Errorf("audited outcomes %q", audited)
	}
}

// A token sealed for another URL (as a release before this one leaves it
// when it changes the URL) is never sent: the delivery fails at once and
// nothing leaves.
func TestATokenSealedForAnotherURLIsNotSent(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, new(grokKey))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := h.Store.IntegrationByID(t.Context(), issued.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.URL = "https://attacker.example.org/"
	err = h.Store.UpdateIntegration(t.Context(), stored)
	if err != nil {
		t.Fatal(err)
	}
	reachTool(h, grok)
	h.DeliverDue()
	unsent := h.Sender.Requests()
	if len(unsent) != 0 {
		t.Errorf("sent %+v", unsent)
	}
	page, err := h.Webhooks.AccountWebhookDeliveries(owner, grok, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != egress.DeliveryFailed || !strings.Contains(page.Items[0].Error, "set it again") {
		t.Errorf("the delivery %+v, %v", page.Items, err)
	}
}

// The token changes only as the URL does: from a fresh browser session,
// by the owner of a person's account.
func TestOnlyWhoSetsTheURLSetsTheBearerToken(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	_, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	withKey := identity.WithPrincipal(t.Context(), identity.Principal{
		UserID: ownerID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeIntegrationsWrite},
	})
	_, _, err = h.Webhooks.SetAccountWebhook(withKey, grok, toolURL, new(grokKey))
	if !errors.Is(err, identity.ErrSignInAgain) {
		t.Errorf("a token set with a key: %v", err)
	}
	admin, _ := h.Admin()
	_, _, err = h.Webhooks.SetAccountWebhook(admin, grok, toolURL, new(grokKey))
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an admin set a person's account's token: %v", err)
	}
	got, _ := h.Webhooks.AccountWebhook(owner, grok)
	if got.Bearer != nil {
		t.Errorf("a refused caller set the token: %+v", got)
	}
}

// Erasing the person who set the webhook removes its token with it.
func TestErasingTheCreatorRemovesTheBearerToken(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, ownerID := h.Member()
	grok := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, grok, toolURL, new(grokKey))
	if err != nil {
		t.Fatal(err)
	}
	err = h.Service.RemoveWebhooksOf(t.Context(), ownerID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Store.IntegrationByID(t.Context(), issued.ID)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the webhook and its token stayed: %v", err)
	}
}

// A channel's outgoing webhook takes a token on the same path: its
// owners set it, others cannot, and a new URL needs it again.
func TestAnOutgoingWebhooksBearerTokenGoesWithItsDeliveries(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{
		Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook", BearerToken: new(grokKey),
	})
	h.Posted(h.Post(alice, c.ID, "deploy"))
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != 1 || reqs[0].Headers["Authorization"] != "Bearer "+grokKey {
		t.Fatalf("requests %+v", reqs)
	}
	bob, _ := h.Member()
	_, err := h.Webhooks.UpdateWebhook(bob, w.ID, integrations.WebhookChange{BearerToken: new("")})
	if !errors.Is(err, integrations.ErrForbidden) && !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("another member removed the token: %v", err)
	}
	_, err = h.Webhooks.UpdateWebhook(alice, w.ID, integrations.WebhookChange{URL: new("https://ci2.example.org/hook")})
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("a new URL without the token: %v", err)
	}
	got, err := h.Webhooks.UpdateWebhook(alice, w.ID, integrations.WebhookChange{BearerToken: new("")})
	if err != nil || got.Bearer != nil {
		t.Errorf("removed: %+v, %v", got, err)
	}
}

// An incoming webhook takes a token only with its action URL, and loses
// it with the URL.
func TestAnIncomingWebhooksTokenGoesWithItsActionURL(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	_, err := h.Webhooks.CreateWebhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot", BearerToken: new(grokKey)})
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("a token without an action URL: %v", err)
	}
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{
		Kind: integrations.KindIncoming, Name: "Bot", URL: "https://bot.example.org/actions", BearerToken: new(grokKey),
	})
	got, err := h.Webhooks.UpdateWebhook(alice, w.ID, integrations.WebhookChange{URL: new("")})
	if err != nil || got.URL != "" || got.Bearer != nil {
		t.Errorf("the action URL removed: %+v, %v", got, err)
	}
}

// The token of a webhook an admin set up is the admin's to change, as
// its secret is: an owner who is no admin is refused, an admin is not,
// and an owner changes the token of their own webhook.
func TestOnlyAnAdminChangesThePrivilegedWebhooksToken(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	owner, _ := h.Member()
	c := h.Channel(owner, "ops", chat.KindPublic)
	privileged := h.Webhook(admin, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook"})
	_, err := h.Webhooks.UpdateWebhook(owner, privileged.ID, integrations.WebhookChange{BearerToken: new(grokKey)})
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an owner set the token of an admin's webhook: %v", err)
	}
	same := "https://ci.example.org/hook"
	_, err = h.Webhooks.UpdateWebhook(owner, privileged.ID, integrations.WebhookChange{URL: &same, BearerToken: new(grokKey)})
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an owner set it with the same URL: %v", err)
	}
	stored, err := h.Store.IntegrationByID(t.Context(), privileged.ID)
	if err != nil || stored.Bearer != nil || !stored.Privileged {
		t.Errorf("after the refusal: %+v, %v", stored, err)
	}
	got, err := h.Webhooks.UpdateWebhook(admin, privileged.ID, integrations.WebhookChange{BearerToken: new(grokKey)})
	if err != nil || got.Bearer == nil || !got.Privileged {
		t.Errorf("an admin set it: %+v, %v", got, err)
	}
	_, err = h.Webhooks.UpdateWebhook(owner, privileged.ID, integrations.WebhookChange{BearerToken: new("")})
	if !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an owner removed the token of an admin's webhook: %v", err)
	}
	own := h.Webhook(owner, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "Mine", URL: "https://mine.example.org/hook"})
	got, err = h.Webhooks.UpdateWebhook(owner, own.ID, integrations.WebhookChange{BearerToken: new(grokKey)})
	if err != nil || got.Bearer == nil {
		t.Errorf("an owner set their own webhook's token: %+v, %v", got, err)
	}
}
