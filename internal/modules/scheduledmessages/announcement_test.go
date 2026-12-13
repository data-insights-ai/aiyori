// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// A reader of an announcement channel schedules nothing there but a
// reply that stays in its thread, and a
// message scheduled before the channel became one is checked again when
// it is sent: it fails as not_poster.
func TestAScheduledPostFollowsThePostingMode(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	bob, _ := h.Person()
	c := h.Channel(ada, "news")
	if _, err := h.Parts.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	early := h.Schedule(bob, c.ID, "before it changed", time.Hour)
	if _, err := h.Parts.UpdateChannel(ada, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	place := scheduledmessages.Place{ChannelID: c.ID}
	_, err := h.Service.Schedule(bob, scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: h.Now.Add(time.Hour)})
	if !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader schedules: %v", err)
	}
	// A reply is a reader's, but not one also sent to the channel.
	news, err := h.Parts.Post(ada, c.ID, chat.NewMessage{Markdown: "Office closed Friday."})
	if err != nil {
		t.Fatal(err)
	}
	reply := scheduledmessages.Place{ChannelID: c.ID, ThreadRootID: news.ID}
	_, err = h.Service.Schedule(bob, scheduledmessages.NewScheduled{Place: reply, Markdown: "Why?", SendAt: h.Now.Add(time.Hour), AlsoInChannel: true})
	if !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader schedules a reply also in the channel: %v", err)
	}
	if _, err := h.Service.Schedule(bob, scheduledmessages.NewScheduled{Place: reply, Markdown: "Why?", SendAt: h.Now.Add(time.Hour)}); err != nil {
		t.Errorf("a reader schedules a reply: %v", err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	got, err := h.Service.ScheduledMessage(bob, early.ID)
	if err != nil || got.State != scheduledmessages.StateFailed || got.Failure != scheduledmessages.FailureNotPoster {
		t.Errorf("sent after the change: %+v, %v", got, err)
	}
}
