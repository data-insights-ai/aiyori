// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
)

// A reader of an announcement channel keeps a draft of a reply while
// readers reply, never of a message in the channel.
func TestADraftFollowsThePostingMode(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(ada, "news")
	h.Join(ada, c.ID, bobID)
	root := h.Post(ada, c.ID, "We ship on Monday.")
	h.Announce(ada, c.ID, chat.DefaultPosting())
	if _, _, err := h.Service.SaveDraft(bob, drafts.Place{ChannelID: c.ID}, "me too"); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("in the channel: %v", err)
	}
	if _, _, err := h.Service.SaveDraft(bob, drafts.Place{ChannelID: c.ID, ThreadRootID: root.ID}, "when?"); err != nil {
		t.Errorf("in the thread: %v", err)
	}
}
