// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// observingCases are what an observing.Store holds of a channel's
// observer and its pauses.
var observingCases = cases{
	{"a channel's assistant settings and posting are stored with it", channelSettings},
	{"an observer's channels are listed; its pause is set, lifted and listed for billing", observerPauses},
}

func channelSettings(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	c.AssistantMode, c.ObserverID, c.ObservePauseLiftedAt = chat.AssistantObserve, bot, at(2)
	c.ObservePause = chat.ObservePause{Until: at(9), Reason: chat.PauseCap}
	c.Posting = chat.Posting{Mode: chat.PostingAnnouncement, ReaderReactions: true, ReaderReplies: true}
	if err := s.UpdateChannel(ctx, c); err != nil {
		t.Fatal(err)
	}
	got := must(s.ChannelByID(ctx, c.ID))(t)
	if got.AssistantMode != chat.AssistantObserve || got.ObserverID != bot || !got.ObservePauseLiftedAt.Equal(at(2)) || got.ObservePause.Reason != chat.PauseCap ||
		!got.ObservePause.Until.Equal(at(9)) || got.Posting != c.Posting {
		t.Errorf("stored: %+v", got)
	}
}

func observerPauses(t *testing.T, s Store) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	observed := func(name string) chat.Channel {
		t.Helper()
		c := channel(t, s, chat.KindPublic, name, ada, 1)
		c.AssistantMode, c.ObserverID = chat.AssistantObserve, bot
		if err := s.UpdateChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	first, second := observed("first"), observed("second")
	channel(t, s, chat.KindPublic, "quiet", ada, 1)
	if got := channelIDs(must(s.ChannelsObservedBy(ctx, bot))(t), chanID); !slices.Equal(got, sorted(first.ID, second.ID)) {
		t.Errorf("observed by the assistant: %v", got)
	}
	if err := s.SetObservePause(ctx, first.ID, chat.ObservePause{Until: at(20), Reason: chat.PauseBilling}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetObservePause(ctx, second.ID, chat.ObservePause{Until: at(20), Reason: chat.PauseCap}); err != nil {
		t.Fatal(err)
	}
	got := must(s.ChannelByID(ctx, first.ID))(t)
	if got.ObservePause.Reason != chat.PauseBilling || !got.ObservePause.Until.Equal(at(20)) || got.ObserverID != bot {
		t.Errorf("paused, the observer stays: %+v", got)
	}
	if got := channelIDs(must(s.ChannelsPausedForBilling(ctx, at(10)))(t), chanID); !slices.Equal(got, []uuid.UUID{first.ID}) {
		t.Errorf("paused for billing: %v", got)
	}
	if got := must(s.ChannelsPausedForBilling(ctx, at(20)))(t); len(got) != 0 {
		t.Errorf("paused for billing after the pause: %v", got)
	}
	if err := s.LiftObservePause(ctx, first.ID, at(11)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ChannelByID(ctx, first.ID))(t); got.ObservePause != (chat.ObservePause{}) || !got.ObservePauseLiftedAt.Equal(at(11)) {
		t.Errorf("lifted: %+v", got)
	}
}
