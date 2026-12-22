// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

func TestDeliveriesOfAPrivilegedWebhookMayGoInside(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	owner, _ := h.Member()
	c := h.Channel(owner, "ops", chat.KindPublic)
	h.Webhook(owner, c.ID, integrationstest.NewWebhook{Kind: integrations.KindOutgoing, Name: "Owner's", URL: "https://hooks.example.org/a"})
	h.Webhook(admin, c.ID, integrationstest.NewWebhook{Kind: integrations.KindOutgoing, Name: "Admin's", URL: "https://hooks.example.org/b"})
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
