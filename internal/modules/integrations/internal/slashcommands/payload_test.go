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
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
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
// today (ADR 0033), whatever logs its call, and so do its headers and
// signature under a fixed secret and clock, with the bearer token only
// where one is set.
func TestTheCommandPayloadKeepsItsBytes(t *testing.T) {
	for name, bearer := range map[string]string{"without a bearer token": "", "with one": "deploy-key"} {
		t.Run(name, func(t *testing.T) {
			h := integrationstest.NewHarness(t, integrations.WithRandom(integrationstest.Zeros{}))
			admin, _ := h.Admin()
			in := integrations.NewCommand{
				Name: "deploy", Description: "Run deploy", URL: "https://cmd.example.org/deploy", Visibility: module.SlashPrivate,
			}
			if bearer != "" {
				in.BearerToken = &bearer
			}
			cmd, err := h.Commands.CreateCommand(admin, in)
			if err != nil || cmd.Secret != integrationstest.ZeroSaltSecret {
				t.Fatalf("create %v, secret %s", err, cmd.Secret)
			}
			alice, aliceID := h.Member()
			c := h.Channel(alice, "ops", chat.KindPublic)
			_, err = h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy", Arguments: "prod"})
			if err != nil {
				t.Fatal(err)
			}
			reqs := h.Sender.Requests()
			d := h.Store.AllDeliveries()
			if len(reqs) != 1 || len(d) != 1 {
				t.Fatalf("requests %d, deliveries %+v", len(reqs), d)
			}
			want := fmt.Sprintf(`{"type":"command","deliveryId":"%s","command":"deploy","arguments":"prod","channelId":"%s",`+
				`"channelName":"ops","userId":"%s","visibility":"private"}`, d[0].ID, c.ID, aliceID)
			got := string(reqs[0].Body)
			if got != want {
				t.Errorf("payload\n got %s\nwant %s", got, want)
			}
			integrationstest.PinnedHeaders(t, reqs[0], integrationstest.ZeroSaltSecret, d[0].ID.String(), 1795770000, bearer)
		})
	}
}
