// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

func TestOnlyAnAdminsIntegrationNotifiesAWholeChannel(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	owner, _ := h.Member()
	c := h.Channel(owner, "deploys", chat.KindPublic)
	owners := h.Webhook(owner, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "Owner's bot"})
	admins := h.Webhook(admin, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "Admin's bot"})
	all := webhooks.IncomingMessage{Markdown: "<@channel> deploy failed"}
	if _, err := h.Receive(t.Context(), owners.ID, owners.Secret, all); !errors.Is(err, integrations.ErrNotifyAllRefused) {
		t.Errorf("an owner's webhook: %v", err)
	}
	if _, err := h.Receive(t.Context(), owners.ID, owners.Secret, webhooks.IncomingMessage{Markdown: "`<@channel>` in code"}); err != nil {
		t.Errorf("a token in code: %v", err)
	}
	if _, err := h.Receive(t.Context(), admins.ID, admins.Secret, all); err != nil {
		t.Errorf("an admin's webhook: %v", err)
	}
}

// Each webhook reads the message as its own account: one whose account
// left the channel sends nothing, and the others still send.
func TestEachOutgoingWebhookIsJudgedByItsOwnAccount(t *testing.T) {
	h := integrationstest.NewHarness(t)
	owner, _ := h.Member()
	c := h.Channel(owner, "ops", chat.KindPrivate)
	gone := h.Webhook(owner, c.ID, integrationstest.NewWebhook{Kind: integrations.KindOutgoing, Name: "Gone", URL: "https://hooks.example.org/gone"})
	h.Webhook(owner, c.ID, integrationstest.NewWebhook{Kind: integrations.KindOutgoing, Name: "Stays", URL: "https://hooks.example.org/stays"})
	if err := h.Parts.RemoveMember(owner, c.ID, gone.AccountID); err != nil {
		t.Fatal(err)
	}
	h.Posted(h.Post(owner, c.ID, "hello"))
	h.DeliverDue()
	requests := h.Sender.Requests()
	if len(requests) != 1 || requests[0].URL != "https://hooks.example.org/stays" {
		t.Errorf("requests %+v", requests)
	}
}
