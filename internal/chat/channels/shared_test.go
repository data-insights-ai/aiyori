// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

func TestAProfileListsTheChannelsBothAreIn(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	both := h.Channel(ada, "team", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, both.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.Channel(ada, "alone", chat.KindPublic)
	over := h.Channel(ada, "over", chat.KindPublic)
	if _, err := h.Channels.AddMember(ada, over.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.UpdateChannel(ada, over.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	h.Channel(bob, "bobs", chat.KindPrivate)
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID}); err != nil {
		t.Fatal(err)
	}
	page, err := h.Channels.SharedChannels(ada, bobID, uuid.UUID{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != both.ID {
		t.Errorf("shared channels %+v, want only #team, not the archived #over", page.Items)
	}
}
