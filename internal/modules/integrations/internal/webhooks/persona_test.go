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

// A webhook posts under the name and emoji its message names only once
// whoever manages it allows that; an icon that is no emoji is left out,
// and an outgoing webhook has nothing to allow.
func TestAWebhookPostsUnderANameAndEmojiItsOwnerAllows(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy bot"})
	asked := webhooks.IncomingMessage{Markdown: "live", Persona: chat.Persona{Name: "Release train", Emoji: "🚂"}}
	if m, err := h.Receive(t.Context(), w.ID, w.Secret, asked); err != nil || m.Persona != nil {
		t.Errorf("not allowed: %+v, %v", m.Persona, err)
	}
	if _, err := h.Webhooks.UpdateWebhook(alice, w.ID, integrations.WebhookChange{Overrides: new(true)}); err != nil {
		t.Fatal(err)
	}
	m, err := h.Receive(t.Context(), w.ID, w.Secret, asked)
	if err != nil || m.Persona == nil || *m.Persona != (chat.Persona{Name: "Release train", Emoji: "🚂"}) || m.AuthorID != w.AccountID {
		t.Errorf("allowed: %+v, %v", m.Persona, err)
	}
	asked.Persona.Emoji = ":ghost:"
	if m, err := h.Receive(t.Context(), w.ID, w.Secret, asked); err != nil || m.Persona.Emoji != ":ghost:" {
		t.Errorf("a custom emoji's name: %+v, %v", m.Persona, err)
	}
	asked.Persona.Emoji = "https://example.org/icon.png"
	if m, err := h.Receive(t.Context(), w.ID, w.Secret, asked); err != nil || m.Persona.Emoji != "" || m.Persona.Name != "Release train" {
		t.Errorf("no emoji: %+v, %v", m.Persona, err)
	}
	out := integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/", Overrides: true}
	if _, err := h.Webhooks.CreateWebhook(alice, c.ID, out); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("an outgoing webhook allowing overrides: %v", err)
	}
}
