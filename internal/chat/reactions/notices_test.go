// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Adding or taking back a reaction asks notify, in its transaction, to
// bring the author's one entry about the message in line; a reaction to
// one's own message asks nothing.
func TestAReactionAsksNotifyToTellTheAuthor(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, c.ID, "Shipped.")
	h.Store.Notices()

	if err := h.service.React(ada, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	if got := h.Store.Notices(); len(got) != 0 {
		t.Errorf("own reaction: %+v, want nothing", got)
	}
	if err := h.service.React(bob, m.ID, "🎉"); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Unreact(bob, m.ID, "🎉"); err != nil {
		t.Fatal(err)
	}
	got := h.Store.Notices()
	if len(got) != 2 {
		t.Fatalf("notices = %+v, want one per change", got)
	}
	for _, n := range got {
		r, ok := n.(notify.Request)
		if !ok || r.ID != notify.ReactionRequestID(m.ID, adaID) || r.ActorID != bobID || r.MessageID != m.ID ||
			len(r.Recipients) != 1 || r.Recipients[0] != (notify.Recipient{UserID: adaID, Source: notify.SourceReaction}) {
			t.Errorf("notice = %+v, want ada's reaction entry, changed by bob", n)
		}
	}
}
