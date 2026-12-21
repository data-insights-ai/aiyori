// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// workflowPosts is the workflows module as a copied webhook's old URL
// reaches it: it notes what it was handed.
type workflowPosts struct {
	id   uuid.UUID
	body string
	with integrations.CopiedPost
}

func (p *workflowPosts) PostCopied(_ context.Context, id uuid.UUID, body []byte, with integrations.CopiedPost) (chat.MessageView, error) {
	p.id, p.body, p.with = id, string(body), with
	return chat.MessageView{ID: uuid.NewV7()}, nil
}

// A copied incoming webhook's old URL checks the message as before and
// hands it to its workflow with the thread, the display name where the
// webhook allows one and the mentions as written.
func TestACopiedIncomingWebhookPostsThroughItsWorkflow(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	plain := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Alerts"})
	named := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Builds", Overrides: true})
	in := webhooks.IncomingMessage{Markdown: "built", ThreadRootID: uuid.NewV7(), Persona: chat.Persona{Name: "CI"}}
	if _, err := h.Webhooks.ReceiveCopied(t.Context(), plain.ID, []byte(`{}`), in); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("a webhook not copied: %v", err)
	}
	for _, w := range []integrations.Issued{plain, named} {
		if err := h.Service.MarkCopied(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Webhooks.ReceiveCopied(t.Context(), plain.ID, []byte(`{}`), in); !errors.Is(err, integrations.ErrUnavailable) {
		t.Errorf("without the workflows module: %v", err)
	}
	posts := &workflowPosts{}
	h.Service.UseWorkflowPosts(posts)
	all := webhooks.IncomingMessage{Markdown: "<@channel>"}
	_, err := h.Webhooks.ReceiveCopied(t.Context(), plain.ID, []byte(`{"text":"<@channel>"}`), all)
	if !errors.Is(err, integrations.ErrNotifyAllRefused) || posts.id != (uuid.UUID{}) {
		t.Errorf("a channel's mention: %v, handed %+v", err, posts)
	}
	if _, err := h.Webhooks.ReceiveCopied(t.Context(), plain.ID, []byte(`{"text":"built"}`), in); err != nil {
		t.Fatal(err)
	}
	if posts.id != plain.ID || posts.body != `{"text":"built"}` || posts.with.ThreadRootID != in.ThreadRootID || posts.with.Persona != nil ||
		!posts.with.Mentions || posts.with.Attach != nil {
		t.Errorf("handed %+v; want the thread, no display name and no files", posts)
	}
	if _, err := h.Webhooks.ReceiveCopied(t.Context(), named.ID, []byte(`{"text":"built"}`), in); err != nil {
		t.Fatal(err)
	}
	if posts.with.Persona == nil || posts.with.Persona.Name != "CI" {
		t.Errorf("handed %+v; want the display name the webhook allows", posts.with)
	}
}
