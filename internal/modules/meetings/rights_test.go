// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
)

// An import reads the creator's meetings with their sign-in: another
// manager of the channel asks for none, and a feed limited to a meeting
// takes no other, by its ID at once and by an instance's UUID once the
// tool says whose instance it is, before anything is posted.
func TestOnlyTheFeedsCreatorImportsAndOnlyTheFeedsMeeting(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{MeetingID: "85746065432"})
	if _, err := m.imports.ImportMeeting(m.admin, f.ID, "inst-1"); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("another manager: %v", err)
	}
	if _, err := m.imports.ImportMeeting(m.owner, f.ID, "111"); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("another meeting's ID: %v", err)
	}
	m.tool.Transcripts["inst-2"] = meetings.Transcript{Meeting: "111", Instance: "inst-2", VTT: []byte(vtt)}
	other, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.imports.ImportMeeting(m.owner, f.ID, "inst-1"); err != nil {
		t.Fatal(err)
	}
	m.importDue()
	for _, i := range m.store.AllImports() {
		if i.ID != other.ID {
			if i.Status != meetings.ImportImported {
				t.Errorf("the feed's meeting: %+v", i)
			}
			continue
		}
		if i.Status != meetings.ImportFailed || i.Error != "the meeting is not the one the feed takes" {
			t.Errorf("another meeting's instance: %+v", i)
		}
		if _, err := m.chats.Message(m.owner, i.MessageID); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("another meeting's transcript was posted: %v", err)
		}
	}
}

// The summary runs for the creator and the transcripts come from their
// account: another manager may drop the assistant or limit the feed to
// one meeting, never choose an assistant or widen the meetings.
func TestAnotherManagerOnlyNarrowsAFeed(t *testing.T) {
	m := newMeetings(t)
	f := m.connect(meetings.FeedSettings{})
	if _, err := m.feeds.UpdateFeed(m.admin, f.ID, meetings.FeedSettings{AssistantID: m.assistant}); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("another manager chooses the assistant: %v", err)
	}
	if _, err := m.feeds.UpdateFeed(m.owner, f.ID, meetings.FeedSettings{AssistantID: m.assistant}); err != nil {
		t.Fatalf("the creator chooses the assistant: %v", err)
	}
	got, err := m.feeds.UpdateFeed(m.admin, f.ID, meetings.FeedSettings{MeetingID: "85746065432"})
	if err != nil || got.AssistantID != (uuid.UUID{}) || got.MeetingID != "85746065432" {
		t.Fatalf("another manager narrows: %+v %v", got, err)
	}
	for name, in := range map[string]meetings.FeedSettings{
		"every meeting again": {},
		"another meeting":     {MeetingID: "111"},
		"an assistant again":  {AssistantID: m.assistant, MeetingID: "85746065432"},
	} {
		if _, err := m.feeds.UpdateFeed(m.admin, f.ID, in); !errors.Is(err, meetings.ErrForbidden) {
			t.Errorf("another manager, %s: %v", name, err)
		}
	}
	if _, err := m.feeds.UpdateFeed(m.owner, f.ID, meetings.FeedSettings{}); err != nil {
		t.Errorf("the creator widens: %v", err)
	}
}

// A demo instance sets up no meeting tool and connects no channel to one.
func TestDemoModeRefusesMeetingTools(t *testing.T) {
	h := newHarness(t, true)
	admin, _ := h.admin()
	in := meetings.AppInput{ClientID: "client", ClientSecret: "cs", WebhookSecret: "wh"}
	if _, err := h.service.SetApp(admin, meetings.ToolZoom, in); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("a meeting tool in demo mode: %v", err)
	}
	owner, _ := h.member()
	c := h.channel(owner, "standup", chat.KindPublic)
	start := feeds.SignInStart{ChannelID: c.ID, Tool: meetings.ToolZoom}
	if _, err := h.feeds.StartSignIn(owner, start); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("connecting in demo mode: %v", err)
	}
}
