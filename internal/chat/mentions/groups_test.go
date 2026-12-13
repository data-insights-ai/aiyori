// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// withGroups hands the harness's service g as its Groups port.
func withGroups(h *chattest.Stack, g chattest.Groups) { h.Service.SetGroups(g) }

func groupMention(id uuid.UUID) string { return "<@group:" + id.String() + ">" }

func TestAGroupMentionReachesItsMembersWhoMayRead(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, carlaID := h.Member()
	_, outsiderID := h.Member()
	backend := uuid.NewV7()
	withGroups(h, chattest.Groups{backend: {adaID, bobID, carlaID, outsiderID}})
	c := h.Channel(ada, "backend", chat.KindPrivate)
	for _, id := range []uuid.UUID{bobID, carlaID} {
		if _, err := h.Channels.AddMember(ada, c.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	m := h.Post(ada, c.ID, "deploy? "+groupMention(backend)+" "+chattest.Mention(carlaID)+" `"+groupMention(uuid.NewV7())+"`")
	got, err := h.Store.MentionsOfMessage(t.Context(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b uuid.UUID) int { return a.Compare(b) })
	want := []uuid.UUID{bobID, carlaID}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return a.Compare(b) })
	if !slices.Equal(got, want) {
		t.Errorf("mentioned %v, want the members who read the channel but the author: %v", got, want)
	}
	if got := mentionsOf(t, h, bob); got != 1 {
		t.Errorf("bob has %d mentions", got)
	}
}

func TestAGroupMentionStopsAtMaxMentions(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	big := uuid.NewV7()
	var members []uuid.UUID
	for range mentions.MaxMentions + 10 {
		_, id := h.Member()
		members = append(members, id)
	}
	withGroups(h, chattest.Groups{big: members})
	m := h.Post(ada, c.ID, groupMention(big))
	if got, _ := h.Store.MentionsOfMessage(t.Context(), m.ID); len(got) != mentions.MaxMentions {
		t.Errorf("%d mentioned, want %d", len(got), mentions.MaxMentions)
	}
}
