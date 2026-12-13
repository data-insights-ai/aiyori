// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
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
