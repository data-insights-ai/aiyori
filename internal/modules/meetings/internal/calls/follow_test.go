// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

const topic = "projects/aiyori-test/topics/meet-events"

// withTranscripts names the topic, so the calls' transcripts come in.
func (s *setup) withTranscripts() meetings.CallSettings {
	s.t.Helper()
	admin := identity.WithPrincipal(s.t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	c, err := s.calls.SetCallSettings(admin, meetings.ToolGoogle, meetings.Push{Topic: topic, Account: "push@aiyori-test.iam.gserviceaccount.com"})
	if err != nil || c.AccountID == (uuid.UUID{}) {
		s.t.Fatalf("%+v %v", c, err)
	}
	return c
}

// followed is the calls the store follows.
func (s *setup) followed() []meetings.FollowedCall {
	s.t.Helper()
	list, err := s.store.CallsOf(s.t.Context(), s.userID)
	if err != nil {
		s.t.Fatal(err)
	}
	return list
}

// A call started in a channel while transcripts come in is followed: the
// app's account joins the channel, and the worker subscribes to the
// call's events with the person's grant. A direct conversation's call is
// not followed.
func TestACallInAChannelIsFollowed(t *testing.T) {
	s := newSetup(t)
	app := s.withTranscripts()
	s.now = s.now.Add(time.Minute)
	s.scope = meetingstest.FollowScope
	s.connect()
	posted, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{Title: "Weekly"})
	if err != nil {
		t.Fatal(err)
	}
	if c, err := s.chats.Channel(meetings.AsAccount(t.Context(), app.AccountID), s.channel.ID); err != nil || c.Role == "" {
		t.Fatalf("the app's account is no member: %+v %v", c, err)
	}
	list := s.followed()
	if len(list) != 1 || list[0].Space != posted.Call.Space || list[0].ChannelID != s.channel.ID || list[0].Title != "Weekly" || list[0].Subscription != "" {
		t.Fatalf("followed %+v", list)
	}
	if err := s.calls.FollowCalls(t.Context()); err != nil {
		t.Fatal(err)
	}
	subs := s.tool.Subscriptions()
	if len(subs) != 1 || subs[0].Space != posted.Call.Space || subs[0].Topic != topic || subs[0].User != "ada@example.org" {
		t.Fatalf("subscriptions %+v", subs)
	}
	if got := s.followed()[0]; got.Subscription != subs[0].Name || !got.ExpiresAt.Equal(subs[0].Expires) || !got.DueAt.Before(*got.ExpiresAt) {
		t.Errorf("stored %+v", got)
	}
	dm, err := s.chats.OpenDirect(s.person, []uuid.UUID{s.userID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.calls.CreateCall(s.person, dm.ID, calls.CallInput{}); err != nil || len(s.followed()) != 1 {
		t.Errorf("a direct conversation's call: %v, %d followed", err, len(s.followed()))
	}
}

// A grant made before transcripts came in lacks their scope: the person
// connects again, which asks for it; once they declined it since, their
// calls are created and not followed. Without transcripts, nothing is
// followed.
func TestTheTranscriptScopeIsAskedForWhenFirstNeeded(t *testing.T) {
	s := newSetup(t)
	s.connect()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil || len(s.followed()) != 0 {
		t.Fatalf("without transcripts: %v, %d followed", err, len(s.followed()))
	}
	s.now = s.now.Add(time.Minute)
	s.withTranscripts()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !meetings.IsNotConnected(err) {
		t.Fatalf("an older grant: %v", err)
	}
	s.now = s.now.Add(time.Minute)
	s.connect() // declined the scope
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil || len(s.followed()) != 0 {
		t.Fatalf("declined: %v, %d followed", err, len(s.followed()))
	}
	s.scope = "other " + meetingstest.FollowScope
	s.connect()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil || len(s.followed()) != 1 {
		t.Fatalf("granted: %v, %d followed", err, len(s.followed()))
	}
}

// A subscription is renewed before it lapses: with a lifetime of an hour,
// the call is due halfway, and the renewal moves its end; one that
// lapsed meanwhile is made anew, a failure is tried again later, and a
// call followed long enough goes.
func TestASubscriptionIsRenewedBeforeItLapses(t *testing.T) {
	s := newSetup(t)
	s.withTranscripts()
	s.now = s.now.Add(time.Minute)
	s.scope = meetingstest.FollowScope
	s.tool.Lifetime = time.Hour
	s.connect()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil {
		t.Fatal(err)
	}
	follow := func() meetings.FollowedCall {
		t.Helper()
		if err := s.calls.FollowCalls(t.Context()); err != nil {
			t.Fatal(err)
		}
		return s.followed()[0]
	}
	first := follow()
	if want := first.ExpiresAt.Add(-30 * time.Minute); !first.DueAt.Equal(want) {
		t.Fatalf("due %v, want %v", first.DueAt, want)
	}
	s.now = first.DueAt.Add(-time.Second)
	if c := follow(); s.tool.Renewals() != 0 || !c.ExpiresAt.Equal(*first.ExpiresAt) {
		t.Fatalf("renewed early: %+v", c)
	}
	s.now = first.DueAt
	renewed := follow()
	if s.tool.Renewals() != 1 || renewed.Subscription != first.Subscription || !renewed.ExpiresAt.After(*first.ExpiresAt) || !s.now.Before(*first.ExpiresAt) {
		t.Fatalf("renewal %+v, %d renewals", renewed, s.tool.Renewals())
	}
	s.now = renewed.ExpiresAt.Add(time.Minute) // the worker was down: it lapsed
	again := follow()
	if again.Subscription == first.Subscription || len(s.tool.Subscriptions()) != 2 || !again.ExpiresAt.After(s.now) {
		t.Fatalf("not made anew: %+v", again)
	}
	s.tool.FollowFail = meetings.ErrUnavailable
	s.now = again.DueAt
	if err := s.calls.FollowCalls(t.Context()); !errors.Is(err, meetings.ErrUnavailable) {
		t.Fatalf("a failure: %v", err)
	}
	if c := s.followed()[0]; !c.DueAt.Equal(s.now.Add(15 * time.Minute)) {
		t.Errorf("retried at %v", c.DueAt)
	}
	s.tool.FollowFail = nil
	s.now = again.CreatedAt.Add(calls.FollowFor)
	if err := s.calls.FollowCalls(t.Context()); err != nil || len(s.followed()) != 0 {
		t.Errorf("followed past its end: %v, %+v", err, s.followed())
	}
}

// A call goes with its person's connection: once they disconnected the
// account, the call is no longer followed when it is next renewed.
func TestAFollowedCallGoesWithTheConnection(t *testing.T) {
	s := newSetup(t)
	s.withTranscripts()
	s.now = s.now.Add(time.Minute)
	s.scope = meetingstest.FollowScope
	c := s.connect()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil || len(s.followed()) != 1 {
		t.Fatalf("%v", err)
	}
	s.kept.Disconnect(c)
	if err := s.store.DelayCall(t.Context(), s.followed()[0].ID, s.now); err != nil {
		t.Fatal(err)
	}
	if err := s.calls.FollowCalls(t.Context()); err != nil || len(s.followed()) != 0 {
		t.Errorf("still followed: %v, %+v", err, s.followed())
	}
}

// followedCall starts a call that is followed, with transcripts coming in.
func (s *setup) followedCall() {
	s.t.Helper()
	s.withTranscripts()
	s.now = s.now.Add(time.Minute)
	s.scope = meetingstest.FollowScope
	s.connect()
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); err != nil || len(s.followed()) != 1 {
		s.t.Fatalf("%v, %d followed", err, len(s.followed()))
	}
}

// The admin's topic and push account are audited. A call is no longer
// followed once the topic is cleared or Google's app removed, nor once
// its channel is archived; nothing is subscribed for it.
func TestAFollowEndsWithTheTopicAndTheChannel(t *testing.T) {
	s := newSetup(t)
	s.followedCall()
	var d map[string]string
	for _, e := range s.audit.entries {
		if e.Action == audit.MeetingCallSettingsSet {
			d = e.Details
		}
	}
	if d["pubsubTopic"] != topic || d["pushServiceAccount"] != "push@aiyori-test.iam.gserviceaccount.com" {
		t.Errorf("audited %v", d)
	}
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	if _, err := s.calls.SetCallSettings(admin, meetings.ToolGoogle, meetings.Push{}); err != nil || len(s.followed()) != 0 {
		t.Fatalf("topic cleared: %v, %+v", err, s.followed())
	}
	s.followedCall()
	if err := s.calls.CallAppChanged(t.Context(), meetings.ToolGoogle, true); err != nil || len(s.followed()) != 0 {
		t.Fatalf("app removed: %v, %+v", err, s.followed())
	}
	s.followedCall()
	archived := true
	if _, err := s.chats.UpdateChannel(s.person, s.channel.ID, channels.ChannelChange{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if err := s.calls.FollowCalls(t.Context()); err != nil || len(s.followed()) != 0 || len(s.tool.Subscriptions()) != 0 {
		t.Errorf("channel archived: %v, %+v, %d subscriptions", err, s.followed(), len(s.tool.Subscriptions()))
	}
}

// A call the tool refuses brings no account into the channel.
func TestARefusedCallAddsNoAccountToTheChannel(t *testing.T) {
	s := newSetup(t)
	app := s.withTranscripts()
	s.now = s.now.Add(time.Minute)
	s.scope = meetingstest.FollowScope
	s.connect()
	s.tool.CallError = meetings.ErrForbidden
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !errors.Is(err, meetings.ErrForbidden) {
		t.Fatalf("%v", err)
	}
	if c, err := s.chats.Channel(meetings.AsAccount(t.Context(), app.AccountID), s.channel.ID); err == nil && c.Role != "" {
		t.Errorf("the app's account joined: %+v", c)
	}
}
