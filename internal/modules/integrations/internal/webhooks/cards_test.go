// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// A webhook's message attachments become cards under its text, a message
// of them alone included; past the limits it is refused.
func TestAWebhookPostsCards(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "CI"})
	card := rich.Card{
		Color: "good", Title: "Build 42", TitleLink: "https://ci.example.org/42",
		Fields: []rich.CardField{{Title: "Branch", Value: "main", Short: true}},
	}
	m, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Cards: []rich.Card{card}})
	if err != nil || len(m.Cards) != 1 || m.Cards[0].Title != "Build 42" || m.Markdown != "" {
		t.Fatalf("cards alone: %+v, %v", m.Cards, err)
	}
	stored, err := h.ChatData.MessageByID(t.Context(), m.ID)
	if err != nil || len(stored.Cards) != 1 || stored.Cards[0].Fields[0].Value != "main" {
		t.Errorf("stored %+v, %v", stored.Cards, err)
	}
	many := make([]rich.Card, rich.MaxCards+1)
	if _, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Markdown: "x", Cards: many}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("too many cards: %v", err)
	}
}
