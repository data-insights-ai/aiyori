// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A listed host is for integrations an admin made: a channel owner's
// webhook may not point there, and plain http goes only there.
func TestOnlyAnAdminsWebhookTargetsAListedHost(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	owner, _ := h.Member()
	c := h.Channel(owner, "ops", chat.KindPublic)
	h.Hosts["ci.internal:8080"] = true
	listed := integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "http://ci.internal:8080/hook"}
	if _, err := h.Webhooks.CreateWebhook(owner, c.ID, listed); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("an owner's webhook to a listed host: %v", err)
	}
	plain := integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "http://ci.example.org/hook"}
	if _, err := h.Webhooks.CreateWebhook(owner, c.ID, plain); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("http to a public host: %v", err)
	}
	w, err := h.Webhooks.CreateWebhook(admin, c.ID, listed)
	if err != nil || !w.Privileged {
		t.Fatalf("an admin's webhook: %+v, %v", w.Integration, err)
	}
	// The owner may still change the trigger words, but a new URL from
	// them takes the privilege away, and a listed URL with it.
	_, err = h.Webhooks.UpdateWebhook(owner, w.ID, integrations.WebhookChange{URL: new("http://ci.internal:8080/other")})
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("an owner moving it to a listed URL: %v", err)
	}
	changed, err := h.Webhooks.UpdateWebhook(owner, w.ID, integrations.WebhookChange{URL: new("https://ci.example.org/hook")})
	if err != nil || changed.Privileged {
		t.Errorf("an owner's new URL: %+v, %v", changed, err)
	}
}

func TestDeliveriesOfAPrivilegedWebhookMayGoInside(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	owner, _ := h.Member()
	c := h.Channel(owner, "ops", chat.KindPublic)
	h.Webhook(owner, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "Owner's", URL: "https://hooks.example.org/a"})
	h.Webhook(admin, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "Admin's", URL: "https://hooks.example.org/b"})
	h.Posted(h.Post(owner, c.ID, "hello"))
	h.DeliverDue()
	internal := map[string]bool{}
	for _, r := range h.Sender.Requests() {
		internal[r.URL] = r.Internal
	}
	if internal["https://hooks.example.org/a"] || !internal["https://hooks.example.org/b"] {
		t.Errorf("internal per URL %v", internal)
	}
}
