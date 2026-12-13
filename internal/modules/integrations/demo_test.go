// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A demo instance sends nothing to other servers: outgoing webhooks,
// slash commands, sharing a channel and an incoming
// webhook's action URL are refused, even an admin's; an incoming webhook
// works.
func TestDemoModeRefusesWhatSendsDataOut(t *testing.T) {
	h := integrationstest.NewHarness(t, integrations.WithDemo())
	admin, _ := h.Admin()
	c := h.Channel(admin, "ops", chat.KindPublic)
	out := integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook"}
	if _, err := h.Webhooks.CreateWebhook(admin, c.ID, out); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an outgoing webhook in demo mode = %v, want ErrForbidden", err)
	}
	command := integrations.NewCommand{Name: "deploy", URL: "https://ci.example.org/deploy", Visibility: module.SlashPublic}
	if _, err := h.Commands.CreateCommand(admin, command); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a slash command in demo mode = %v, want ErrForbidden", err)
	}
	in := integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Approvals", URL: "https://ci.example.org/answers"}
	if _, err := h.Webhooks.CreateWebhook(admin, c.ID, in); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an action URL in demo mode = %v, want ErrForbidden", err)
	}
	builds := h.Webhook(admin, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Builds"})
	url := "https://ci.example.org/answers"
	if _, err := h.Webhooks.UpdateWebhook(admin, builds.ID, integrations.WebhookChange{URL: &url}); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("an action URL set in demo mode = %v, want ErrForbidden", err)
	}
}
