// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

func TestWhoIgnoresBroadcastsIsKnownByChannelAndByPerson(t *testing.T) {
	store := notifytest.NewStore()
	s := notify.NewService(store, notifytest.NewConversations())
	ada, bob, general, random := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, o := range []struct {
		user uuid.UUID
		c    notify.ChannelSettings
	}{
		{ada, notify.ChannelSettings{ChannelID: general, IgnoreBroadcasts: true}},
		{ada, notify.ChannelSettings{ChannelID: random, Muted: true}},
		{bob, notify.ChannelSettings{ChannelID: random, IgnoreBroadcasts: true}},
	} {
		if err := store.SaveChannelSettings(t.Context(), o.user, o.c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.IgnoringBroadcasts(t.Context(), general, []uuid.UUID{ada, bob})
	if err != nil || !slices.Equal(got, []uuid.UUID{ada}) {
		t.Errorf("ignoring in general: %v, %v", got, err)
	}
	channels, err := s.BroadcastsIgnoredBy(t.Context(), ada)
	if err != nil || !slices.Equal(channels, []uuid.UUID{general}) {
		t.Errorf("ignored by ada: %v, %v", channels, err)
	}
}
