// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"encoding/json/v2"
	"fmt"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/slashcommands"
)

// What a registered command sends is what the contract's webhooks
// section documents (api/openapi.yaml).
func TestTheCommandPayloadMatchesTheContract(t *testing.T) {
	for name, thread := range map[string]uuid.UUID{"in a thread": uuid.NewV7(), "in the channel": {}} {
		t.Run(name, func(t *testing.T) {
			command, err := json.Marshal(slashcommands.CommandPayload{
				Type: "command", DeliveryID: uuid.NewV7(), Command: "deploy", Arguments: "prod", ChannelID: uuid.NewV7(),
				ChannelName: "ops", UserID: uuid.NewV7(), ThreadRootID: thread, Visibility: string(module.SlashPublic),
			})
			if err != nil {
				t.Fatal(err)
			}
			integrationstest.RoundTrip[api.SlashCommandPayload](t, command)
		})
	}
}

// What a command's URL receives stays byte for byte what receivers parse
// today (ADR 0033), whatever logs its call.
func TestTheCommandPayloadKeepsItsBytes(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	command(h, admin, "deploy", module.SlashPrivate)
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy", Arguments: "prod"}); err != nil {
		t.Fatal(err)
	}
	reqs := h.Sender.Requests()
	d := h.Store.AllDeliveries()
	if len(reqs) != 1 || len(d) != 1 {
		t.Fatalf("requests %d, deliveries %+v", len(reqs), d)
	}
	want := fmt.Sprintf(`{"type":"command","deliveryId":"%s","command":"deploy","arguments":"prod","channelId":"%s",`+
		`"channelName":"ops","userId":"%s","visibility":"private"}`, d[0].ID, c.ID, aliceID)
	if got := string(reqs[0].Body); got != want {
		t.Errorf("payload\n got %s\nwant %s", got, want)
	}
}
