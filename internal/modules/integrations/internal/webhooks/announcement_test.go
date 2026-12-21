// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// An incoming webhook posts in an announcement channel only while its
// account is one of the channel's posters; the sender hears 403.
func TestAnIncomingWebhookPostsInAnAnnouncementChannelAsAPoster(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "releases", chat.KindPrivate)
	w := h.Webhook(alice, c.ID, integrationstest.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy bot"})
	if _, err := h.Parts.UpdateChannel(alice, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	msg := webhooks.IncomingMessage{Markdown: "**v1.2** is live"}
	if _, err := h.Receive(t.Context(), w.ID, w.Secret, msg); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("not a poster: %v", err)
	}
	if _, err := h.Parts.SetPosters(alice, c.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: w.AccountID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Receive(t.Context(), w.ID, w.Secret, msg); err != nil {
		t.Errorf("a poster: %v", err)
	}
}
