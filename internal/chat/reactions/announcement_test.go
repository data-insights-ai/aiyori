// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// Readers of an announcement channel react while readerReactions allows;
// its owner always.
func TestReadersReactAsTheChannelAllows(t *testing.T) {
	h := newHarness(t)
	owner, reader, c := h.Announced(chat.Posting{ReaderReactions: true})
	news := h.Post(owner, c.ID, "We ship on Monday.")
	if err := h.service.React(reader, news.ID, "🎉"); err != nil {
		t.Fatalf("while readers react: %v", err)
	}
	if _, err := h.Channels.UpdateChannel(owner, c.ID, channels.ChannelChange{ReaderReactions: new(false)}); err != nil {
		t.Fatal(err)
	}
	if err := h.service.React(reader, news.ID, "👀"); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("once readers do not: %v", err)
	}
	if err := h.service.React(owner, news.ID, "👀"); err != nil {
		t.Errorf("the owner: %v", err)
	}
}
