// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"encoding/json/v2"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// What an outgoing webhook sends is what the contract's webhooks section
// documents (api/openapi.yaml).
func TestTheOutgoingPayloadMatchesTheContract(t *testing.T) {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	for name, thread := range map[string]uuid.UUID{"in a thread": uuid.NewV7(), "in the channel": {}} {
		t.Run(name, func(t *testing.T) {
			posted, err := json.Marshal(webhooks.OutgoingPayload{
				Type: "message.posted", DeliveryID: uuid.NewV7(), WebhookID: uuid.NewV7(), ChannelID: uuid.NewV7(), ChannelName: "ops",
				MessageID: uuid.NewV7(), AuthorID: uuid.NewV7(), ThreadRootID: thread, Markdown: "deploy", CreatedAt: at,
			})
			if err != nil {
				t.Fatal(err)
			}
			integrationstest.RoundTrip[api.MessagePostedPayload](t, posted)
		})
	}
}
