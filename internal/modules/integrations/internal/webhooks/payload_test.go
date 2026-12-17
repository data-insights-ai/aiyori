// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"encoding/json/v2"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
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

// What an outgoing webhook receives stays byte for byte what receivers
// parse today (ADR 0033), whatever logs its firing.
// So do its headers and signature: under a fixed secret and clock, the
// exact header set, with the bearer token only where one is set.
func TestTheOutgoingPayloadKeepsItsBytes(t *testing.T) {
	for name, bearer := range map[string]string{"without a bearer token": "", "with one": "ci-key"} {
		t.Run(name, func(t *testing.T) {
			h := integrationstest.NewHarness(t, integrations.WithRandom(integrationstest.Zeros{}))
			alice, _ := h.Member()
			c := h.Channel(alice, "ops", chat.KindPublic)
			in := integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook"}
			if bearer != "" {
				in.BearerToken = &bearer
			}
			w := h.Webhook(alice, c.ID, in)
			if w.Secret != integrationstest.ZeroSaltSecret {
				t.Fatalf("secret %s", w.Secret)
			}
			m := h.Post(alice, c.ID, "hello CI")
			h.Posted(m)
			h.DeliverDue()
			d := h.Store.AllDeliveries()
			reqs := h.Sender.Requests()
			if len(d) != 1 || len(reqs) != 1 {
				t.Fatalf("deliveries %+v, requests %d", d, len(reqs))
			}
			want := fmt.Sprintf(`{"type":"message.posted","deliveryId":"%s","webhookId":"%s","channelId":"%s","channelName":"ops",`+
				`"messageId":"%s","authorId":"%s","markdown":"hello CI","createdAt":"2026-11-27T09:00:00Z"}`,
				d[0].ID, w.ID, c.ID, m.ID, m.AuthorID)
			got := string(reqs[0].Body)
			if got != want {
				t.Errorf("payload\n got %s\nwant %s", got, want)
			}
			integrationstest.PinnedHeaders(t, reqs[0], integrationstest.ZeroSaltSecret, d[0].ID.String(), 1795770000, bearer)
		})
	}
}
