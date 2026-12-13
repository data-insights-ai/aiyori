// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// A feed lasts only while the person who connected it is enabled and
// reads its channel: an import due then, and the next event, remove it
// instead of reading their account.
func TestAFeedGoesWithItsCreatorsAccess(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		m := newMeetings(t)
		f := m.connect(meetings.FeedSettings{})
		if _, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-1"); err != nil {
			t.Fatal(err)
		}
		m.principals.Disabled[m.ownerID] = true
		m.importDue()
		m.feedIsGone(f)
	})
	t.Run("no longer reads the channel", func(t *testing.T) {
		m := newMeetings(t)
		m.channel = m.harness.channel(m.owner, "board", chat.KindPrivate)
		if _, err := m.chats.AddMember(m.owner, m.channel.ID, m.adminID); err != nil {
			t.Fatal(err)
		}
		f := m.connectAs(m.admin, meetings.FeedSettings{})
		if err := m.chats.RemoveMember(m.owner, m.channel.ID, m.adminID); err != nil {
			t.Fatal(err)
		}
		if _, err := m.event(meetingstest.FakeEvent{Host: "host-1", Meeting: "85746065432", Instance: "inst-1"}); err != nil {
			t.Fatal(err)
		}
		m.feedIsGone(f)
	})
}

func (m *setup) feedIsGone(f meetings.Feed) {
	m.t.Helper()
	if got := m.store.StoredFeed(f.ID); got.ID == f.ID {
		m.t.Errorf("the feed stays: %+v", got)
	}
	if n := len(m.store.AllImports()); n != 0 {
		m.t.Errorf("%d imports", n)
	}
	if revoked := m.tool.Revoked(); len(revoked) != 1 {
		m.t.Error("its sign-in was not revoked")
	}
}

// Tokens are renewed before the tool lets them lapse; a renewal the tool
// refuses marks the feed, which then takes no event and imports nothing
// until the channel is connected again.
func TestOldTokensAreRenewedAndARefusalAsksToConnectAgain(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	m.now = m.now.Add(61 * 24 * time.Hour)
	if err := m.feeds.RefreshFeeds(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.store.StoredFeed(f.ID); !got.RefreshedAt.Equal(m.now) || got.RefusedAt != nil {
		t.Fatalf("after 61 days: %+v", got)
	}
	m.now = m.now.Add(61 * 24 * time.Hour)
	delete(m.tool.Users, "refresh-1")
	if err := m.feeds.RefreshFeeds(t.Context()); err != nil {
		t.Fatal(err)
	}
	feeds, err := m.feeds.Feeds(m.owner, m.channel.ID)
	if err != nil || len(feeds) != 1 || feeds[0].RefusedAt == nil || !feeds[0].RefusedAt.Equal(m.now) {
		t.Fatalf("a refused renewal: %+v %v", feeds, err)
	}
	if _, err := m.event(meetingstest.FakeEvent{Host: "host-1", Meeting: "85746065432", Instance: "inst-1"}); err != nil {
		t.Fatal(err)
	}
	if n := len(m.store.AllImports()); n != 0 {
		t.Errorf("a refused feed queued %d imports", n)
	}
}

// A meeting asked for by its ID and by its occurrence's UUID is the same
// transcript: the second import finds it there already.
func TestAnOccurrenceIsImportedOnce(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	m.tool.Transcripts["85746065432"] = m.tool.Transcripts["inst-1"]
	for _, ref := range []string{"85746065432", "inst-1"} {
		if _, err := m.imports.ImportMeeting(m.owner, f.ID, ref); err != nil {
			t.Fatal(err)
		}
	}
	m.importDue()
	got := map[meetings.ImportStatus]meetings.Import{}
	for _, i := range m.store.AllImports() {
		got[i.Status] = i
	}
	imported, skipped := got[meetings.ImportImported], got[meetings.ImportSkipped]
	if len(got) != 2 || imported.Instance != "inst-1" || skipped.Error != "the meeting's transcript is here already" {
		t.Fatalf("one imported, one skipped: %+v", got)
	}
	if _, err := m.chats.Message(m.owner, skipped.MessageID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the second import posted: %v", err)
	}
}

// A round of the worker imports what is due and drops the finished
// imports once they are older than the log keeps them.
func TestTheWorkerDropsOldImports(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	if _, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.imports.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.store.AllImports(); len(got) != 1 || got[0].Status != meetings.ImportImported {
		t.Fatalf("imports %+v", got)
	}
	m.now = m.now.Add(31 * 24 * time.Hour)
	if err := m.imports.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.store.AllImports(); len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}
