// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"maps"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// The webhooks of a list of accounts come in one call: the host an
// account's webhook sends to, an integration's account marked, and an
// account with neither left out.
func TestTheWebhooksOfAListOfAccounts(t *testing.T) {
	h := integrationstest.NewHarness(t)
	agent, bot, plain := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, i := range []integrations.Integration{
		{ID: uuid.NewV7(), Kind: integrations.KindAccount, Name: "Agent", AccountID: agent, URL: "https://agent.example:8443/hook"},
		{ID: uuid.NewV7(), Kind: integrations.KindIncoming, Name: "CI", ChannelID: uuid.NewV7(), AccountID: bot},
	} {
		err := h.Store.InsertIntegration(t.Context(), i)
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.Service.WebhooksOf(t.Context(), []uuid.UUID{agent, bot, plain})
	if err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]invocations.Webhook{agent: {Host: "agent.example"}, bot: {Integration: true}}
	if !maps.Equal(got, want) {
		t.Errorf("the webhooks %v, want %v", got, want)
	}
}
