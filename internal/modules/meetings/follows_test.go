// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

const transcriptName = "conferenceRecords/rec-1/transcripts/tr-1"

// push is where Google Meet's events come in.
var push = meetings.Push{Topic: "projects/aiyori-test/topics/meet", Account: "push@aiyori-test.iam.gserviceaccount.com"}

// meet is a setup with Google's app at the connectors module, Google
// Meet bringing its calls' transcripts, the channel's assistant observing
// it, and its owner connected with the transcripts' scope.
type meet struct {
	*setup
	settings meetings.CallSettings
}

func newMeet(t *testing.T) *meet {
	m := &meet{setup: newMeetings(t)}
	m.callApps[meetings.ToolGoogle] = true
	var err error
	m.settings, err = m.service.SetCallSettings(m.admin, meetings.ToolGoogle, push)
	if err != nil {
		t.Fatal(err)
	}
	m.accounts[m.settings.AccountID] = true
	c, err := m.chats.Channel(m.owner, m.channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	c.AssistantMode, c.ObserverID = chat.AssistantObserve, m.assistant
	if err := m.chatData.UpdateChannel(t.Context(), c.Channel); err != nil {
		t.Fatal(err)
	}
	m.now = m.now.Add(time.Minute)
	m.tool.Users["meet-access"] = "owner@example.org"
	m.kept.Connect(meetings.Connection{
		UserID: m.ownerID, Tool: meetings.ToolGoogle, Account: "owner@example.org", Scopes: meetingstest.FollowScope, CreatedAt: m.now,
	}, "meet-access")
	return m
}

// call starts a followed call in the channel as its owner.
func (m *meet) call(title string) calls.Posted {
	m.t.Helper()
	posted, err := m.calls.CreateCall(m.owner, m.channel.ID, calls.CallInput{Title: title})
	if err != nil {
		m.t.Fatal(err)
	}
	return posted
}

// importCalls runs the calls' imports.
func (m *meet) importCalls() []meetings.CallImport {
	m.t.Helper()
	if _, err := m.imports.ImportCallsDue(m.t.Context()); err != nil {
		m.t.Fatal(err)
	}
	return m.store.CallImports()
}

// A transcript Google announces for a call started with /meet in the
// channel arrives there as a thread, posted by Google Meet's account, and
// the channel's observer is woken to summarize it for the person who
// started the call; announced twice, it comes once.
func TestAMeetCallsTranscriptArrivesInItsChannelAndIsSummarized(t *testing.T) {
	m := newMeet(t)
	posted := m.call("Release sync")
	m.tool.CallTranscripts[transcriptName] = meetingstest.CallTranscript{
		Space: posted.Call.Space, Transcript: meetings.Transcript{Start: m.now, Minutes: 25, VTT: []byte(vtt)},
	}
	for range 2 {
		if err := m.imports.ReceiveCallTranscript(t.Context(), callEvent(posted.Call.Space, transcriptName)); err != nil {
			t.Fatal(err)
		}
	}
	imports := m.importCalls()
	if len(imports) != 1 || imports[0].Status != meetings.ImportImported || imports[0].Error != "" {
		t.Fatalf("imports %+v", imports)
	}
	root := imports[0].MessageID
	head, err := m.chats.Message(m.owner, root)
	if err != nil || head.AuthorID != m.settings.AccountID || len(head.Attachments) != 1 {
		t.Fatalf("the transcript's message %+v %v", head, err)
	}
	replies, err := m.chats.Replies(m.owner, root, uuid.UUID{}, 10)
	if err != nil || len(replies.Items) != 2 {
		t.Fatalf("replies %+v %v", replies, err)
	}
	bodies, _ := m.chats.Bodies(m.owner, m.channel.ID, []uuid.UUID{root, replies.Items[1].ID})
	if !strings.Contains(bodies[root], "Release sync") || !strings.Contains(bodies[replies.Items[1].ID], `Alice\: We decide`) {
		t.Errorf("texts %q", bodies)
	}
	jobs := m.chatData.Jobs()
	if len(jobs) != 1 || jobs[0].AssistantID != m.assistant || jobs[0].RequestedBy != m.ownerID || jobs[0].ThreadRootID != root ||
		jobs[0].Wake == nil || jobs[0].Wake.Kind != wakes.WakeMeeting || jobs[0].Wake.ItemID != imports[0].ID {
		t.Fatalf("the observer's job %+v", jobs)
	}
}

// Nothing arrives for a space no call follows, for a transcript of
// another call's space, or once the person who started the call
// disconnected.
func TestOnlyAFollowedCallsTranscriptArrives(t *testing.T) {
	m := newMeet(t)
	posted := m.call("")
	if err := m.imports.ReceiveCallTranscript(t.Context(), callEvent("spaces/nobody", transcriptName)); err != nil || len(m.importCalls()) != 0 {
		t.Fatalf("an unknown space: %v", err)
	}
	m.tool.CallTranscripts[transcriptName] = meetingstest.CallTranscript{Space: "spaces/other", Transcript: meetings.Transcript{VTT: []byte(vtt)}}
	if err := m.imports.ReceiveCallTranscript(t.Context(), callEvent(posted.Call.Space, transcriptName)); err != nil {
		t.Fatal(err)
	}
	if imports := m.importCalls(); len(imports) != 1 || imports[0].Status != meetings.ImportFailed || len(m.chatData.Jobs()) != 0 {
		t.Fatalf("another call's transcript: %+v", imports)
	}
	for _, c := range m.connected() {
		m.kept.Disconnect(c)
	}
	if err := m.imports.ReceiveCallTranscript(t.Context(), callEvent(posted.Call.Space, "conferenceRecords/rec-2/transcripts/tr-2")); err != nil {
		t.Fatal(err)
	}
	imports := m.importCalls()
	skipped := func(i meetings.CallImport) bool { return i.Status == meetings.ImportSkipped }
	if len(imports) != 2 || !slices.ContainsFunc(imports, skipped) || len(m.chatData.Jobs()) != 0 {
		t.Fatalf("after disconnecting: %+v", imports)
	}
}

// An admin names the topic and the push subscription's account together,
// for Google Meet only; the settings show them, their push endpoint, and
// the account that posts. Nobody else reads or changes them.
func TestTheTopicIsSetUpWithItsPushAccount(t *testing.T) {
	m := newMeet(t)
	if m.settings.Push != push || m.service.EventURL(meetings.ToolGoogle) != "https://chat.example.org/api/v1/meeting-events/google" {
		t.Errorf("%+v %s", m.settings, m.service.EventURL(meetings.ToolGoogle))
	}
	if got, err := m.service.CallSettingsOf(m.admin, meetings.ToolGoogle); err != nil || got.Push != push || got.AccountID != m.settings.AccountID {
		t.Errorf("read %+v %v", got, err)
	}
	if _, err := m.service.CallSettingsOf(m.owner, meetings.ToolGoogle); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("the owner reads them: %v", err)
	}
	if _, err := m.service.SetCallSettings(m.owner, meetings.ToolGoogle, meetings.Push{}); !errors.Is(err, meetings.ErrForbidden) {
		t.Errorf("the owner changes them: %v", err)
	}
	if account, err := m.service.PushAccount(t.Context(), meetings.ToolGoogle); err != nil || account != "push@aiyori-test.iam.gserviceaccount.com" {
		t.Errorf("push account %q %v", account, err)
	}
	if _, err := m.service.PushAccount(t.Context(), meetings.ToolZoom); !errors.Is(err, meetings.ErrBadToken) {
		t.Errorf("zoom brings no pushes: %v", err)
	}
	for name, in := range map[string]meetings.Push{
		"topic alone":   {Topic: "projects/aiyori-test/topics/meet"},
		"account alone": {Account: "push@aiyori-test.iam.gserviceaccount.com"},
		"no topic":      {Topic: "meet", Account: "push@aiyori-test.iam.gserviceaccount.com"},
		"no account":    {Topic: "projects/aiyori-test/topics/meet", Account: "push@example.org"},
	} {
		if _, err := m.service.SetCallSettings(m.admin, meetings.ToolGoogle, in); !errors.Is(err, meetings.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := m.service.SetCallSettings(m.admin, meetings.ToolZoom, push); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("a topic for zoom: %v", err)
	}
	again, err := m.service.SetCallSettings(m.admin, meetings.ToolGoogle, push)
	if err != nil || again.AccountID != m.settings.AccountID {
		t.Errorf("set again: %+v %v", again, err)
	}
}

// Once the connectors module tells that Google's app went, /meet goes,
// no call is followed, the settings go and their account posts no more;
// set up again, /meet comes back.
func TestGoogleMeetGoesWithGooglesApp(t *testing.T) {
	m := newMeet(t)
	m.call("Release sync")
	m.callApps[meetings.ToolGoogle] = false
	if err := m.service.CallAppChanged(t.Context(), meetings.ToolGoogle, true); err != nil {
		t.Fatal(err)
	}
	if tools, err := m.service.CallTools(t.Context()); err != nil || len(tools) != 0 {
		t.Errorf("call tools %v %v", tools, err)
	}
	if calls, err := m.store.CallsOf(t.Context(), m.ownerID); err != nil || len(calls) != 0 {
		t.Errorf("followed %+v %v", calls, err)
	}
	if got, err := m.service.CallSettingsOf(m.admin, meetings.ToolGoogle); err != nil || got.Transcripts() || m.accounts[m.settings.AccountID] {
		t.Errorf("settings %+v %v, account enabled %v", got, err, m.accounts[m.settings.AccountID])
	}
	m.callApps[meetings.ToolGoogle] = true
	if err := m.service.CallAppChanged(t.Context(), meetings.ToolGoogle, false); err != nil {
		t.Fatal(err)
	}
	if tools, err := m.service.CallTools(t.Context()); err != nil || !slices.Equal(tools, []meetings.Tool{meetings.ToolGoogle}) {
		t.Errorf("call tools %v %v", tools, err)
	}
}

func callEvent(space, transcript string) meetings.CallEvent {
	return meetings.CallEvent{Tool: meetings.ToolGoogle, Space: space, Transcript: transcript}
}

// An event that names only its subscription finds the call by it.
func TestAnEventFindsItsCallBySubscription(t *testing.T) {
	m := newMeet(t)
	posted := m.call("")
	if err := m.calls.FollowCalls(t.Context()); err != nil {
		t.Fatal(err)
	}
	subs := m.tool.Subscriptions()
	if len(subs) != 1 {
		t.Fatalf("subscriptions %+v", subs)
	}
	ev := meetings.CallEvent{Tool: meetings.ToolGoogle, Subscription: subs[0].Name, Transcript: transcriptName}
	if err := m.imports.ReceiveCallTranscript(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	if imports := m.store.CallImports(); len(imports) != 1 || imports[0].Transcript != transcriptName {
		t.Fatalf("imports %+v of %s", imports, posted.Call.Space)
	}
}

// connected are the owner's Google connections.
func (m *meet) connected() []meetings.Connection {
	m.t.Helper()
	list, err := m.kept.Of(m.t.Context(), m.ownerID, meetings.ToolGoogle)
	if err != nil {
		m.t.Fatal(err)
	}
	return list
}
