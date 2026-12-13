// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// Two transactions that change the same two conversations take their
// positions in one order, whatever order they made the changes in.
func TestPositionsAreTakenInTheOrderOfTheConversations(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	a := h.Channel(ada, "a", chat.KindPublic)
	b := h.Channel(ada, "b", chat.KindPublic)
	first, second := a.ID, b.ID
	if first.Compare(second) > 0 {
		first, second = second, first
	}
	h.Store.Events()
	err := h.Service.Kernel().InTx(ada, func(ctx context.Context, _ chat.Store, events *chat.Events) error {
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, second))
		events.Add(chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(adaID), ChannelID: second})
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, first))
		events.Add(chat.ChannelEvent(chat.MemberAdded, second))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"channel.updated " + chat.ChannelTopic(first), "channels.changed " + chat.UserTopic(adaID),
		"channel.updated " + chat.ChannelTopic(second), "member.added " + chat.ChannelTopic(second),
	}
	if got := chattest.Topics(h.Store.Events()); !slices.Equal(got, want) {
		t.Errorf("written as %v, want %v", got, want)
	}
}
