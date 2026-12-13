// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// A message scheduled before its channel became an announcement channel
// that does not name its author a poster fails as not_poster, and the
// failure is stored and read back.
func TestANotPosterFailureIsStored(t *testing.T) {
	e := newEnv(t)
	s := e.service()
	news, err := e.parts.CreateChannel(e.ada, channels.NewChannel{Name: "news", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.parts.Join(e.bob, news.ID); err != nil {
		t.Fatal(err)
	}
	m, err := s.Schedule(e.bob, scheduledmessages.NewScheduled{ChannelID: news.ID, Markdown: "before it changed", SendAt: e.now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.parts.UpdateChannel(e.ada, news.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	if _, err := s.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := s.ScheduledMessage(e.bob, m.ID)
	if err != nil || got.State != scheduledmessages.StateFailed || got.Failure != scheduledmessages.FailureNotPoster {
		t.Errorf("stored %+v, %v", got, err)
	}
}
