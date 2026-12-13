// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// A person named twice is told once, for the first naming.
func TestARequestReachesEachRecipientOnceAndNeverTheActor(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	r := h.Message(c, bobID,
		notify.Recipient{UserID: adaID, Source: notify.SourceMention},
		notify.Recipient{UserID: adaID, Source: notify.SourceThreadReply},
		notify.Recipient{UserID: bobID, Source: notify.SourceDirect})
	r.Priority = notify.PriorityImportant
	h.Deliver(r)
	h.Deliver(r) // the relay delivers again after a failure

	l := h.List(ada)
	if len(l.Items) != 1 || l.Unread != 1 {
		t.Fatalf("ada has %d notifications, %d unread; want 1", len(l.Items), l.Unread)
	}
	n := l.Items[0]
	if n.Source != notify.SourceMention || n.ChannelID != c || n.MessageID != r.MessageID ||
		n.ActorID != bobID || n.Silenced != "" || n.Priority != notify.PriorityImportant {
		t.Errorf("notification = %+v, want an alerting mention of bob's important message", n)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Type != notify.NotificationCreated || events[0].Topic != notify.UserTopic(adaID) || events[0].NotificationID != n.ID {
		t.Errorf("events = %+v, want one notification.created to ada", events)
	}
}

func TestSilenceFollowsMuteLevelAndDoNotDisturb(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	muted, quiet, dnd := h.Channel(adaID, bobID), h.Channel(adaID, bobID), h.Channel(adaID, bobID)
	for _, c := range []notify.ChannelSettings{{ChannelID: muted, Muted: true}, {ChannelID: quiet, Level: notify.LevelNothing}} {
		if _, err := h.Preferences.SetChannel(ada, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Preferences.SetDND(ada, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	mention := notify.Recipient{UserID: adaID, Source: notify.SourceMention}
	for _, c := range []uuid.UUID{muted, quiet, dnd} {
		h.Deliver(h.Message(c, bobID, mention))
	}
	reminder := h.Message(muted, uuid.UUID{}, notify.Recipient{UserID: adaID, Source: "reminder"})
	reminder.Asked = true
	h.Deliver(reminder)

	all := h.Store.All()
	if len(all) != 4 || slices.ContainsFunc(all, func(n notify.Notification) bool { return !n.Unread() }) {
		t.Fatalf("stored %d notifications, want 4, all unread", len(all))
	}
	want := []notify.Silence{notify.SilencedByMute, notify.SilencedByLevel, notify.SilencedByDND, notify.SilencedByDND}
	for i, n := range all {
		if n.Silenced != want[i] {
			t.Errorf("notification %d (%s) silenced by %q, want %q", i, n.Source, n.Silenced, want[i])
		}
	}
}

func TestKeywordsNotifyMembersWhoseWordsTheTextHolds(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	cyd, cydID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID, cydID)
	change := preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{" Release ", "release"}, TimeZone: "Europe/Vienna"}
	h.Update(ada, change)
	change.Keywords = []string{"ship"}
	h.Update(cyd, change)

	r := h.Message(c, bobID)
	r.Keywords = true
	h.Conversations.Texts[r.MessageID] = "The **release** is out; shipping later."
	h.Deliver(r)

	if l := h.List(ada); len(l.Items) != 1 || l.Items[0].Source != notify.SourceKeyword {
		t.Errorf("ada got %+v, want one keyword notification", l.Items)
	}
	if l := h.List(cyd); len(l.Items) != 0 {
		t.Errorf("cyd got %+v: shipping is not the word ship", l.Items)
	}
}

func TestAnEncryptedMessageMatchesNoKeyword(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	h.Update(ada, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{"release"}, TimeZone: "UTC"})
	r := h.Message(h.Channel(adaID, bobID), bobID)
	r.Keywords = true // no text: the fake has none for the message
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 0 {
		t.Errorf("ada got %+v without any text to match", l.Items)
	}
}

// Every message asks for keyword matches, so a small conversation reads
// its own members and their settings, however many people in the
// workspace have keywords; and a direct message whose other person is
// named already reads no settings for keywords at all.
func TestKeywordsInASmallConversationReadItsMembers(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	change := preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{"release"}, TimeZone: "Europe/Vienna"}
	h.Update(ada, change)
	var outsiders []context.Context
	for range 100 { // as after an import: far more people with keywords than members
		eve, _ := h.Person()
		h.Update(eve, change)
		outsiders = append(outsiders, eve)
	}

	r := h.Message(c, bobID)
	r.Keywords = true
	h.Conversations.Texts[r.MessageID] = "the release is out"
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 1 || l.Items[0].Source != notify.SourceKeyword {
		t.Errorf("ada got %+v, want one keyword notification", l.Items)
	}
	if l := h.List(outsiders[0]); len(l.Items) != 0 {
		t.Errorf("someone with the keyword who is no member got %+v", l.Items)
	}
	if h.Conversations.Listed != 1 {
		t.Errorf("the member list was read %d times, want once: the members are the smaller side", h.Conversations.Listed)
	}

	// The same direct message with and without the question for keywords
	// reads the settings equally often: its only other member is named.
	reads := func(keywords bool) int {
		before := h.Store.SettingsReads()
		direct := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceDirect})
		direct.Keywords = keywords
		h.Conversations.Texts[direct.MessageID] = "the release is out"
		h.Deliver(direct)
		return h.Store.SettingsReads() - before
	}
	if without, with := reads(false), reads(true); with != without {
		t.Errorf("a direct message read settings %d times for keywords, %d without them", with, without)
	}
}

// A large conversation starts from the few people who have keywords and
// asks which of them are in it: it never reads its member list. Someone
// with the keyword who is no member, or whose account is disabled, is
// not told.
func TestKeywordsInALargeConversationStartFromWhoHasKeywords(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	eve, _ := h.Person()
	dan, danID := h.Person()
	_, bobID := h.Person()
	members := []uuid.UUID{adaID, bobID, danID}
	for range 100 {
		members = append(members, uuid.NewV7())
	}
	c := h.Channel(members...)
	change := preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{"release"}, TimeZone: "Europe/Vienna"}
	h.Update(ada, change)
	h.Update(eve, change) // no member
	h.Update(dan, change)
	h.Conversations.Disabled[danID] = true

	r := h.Message(c, bobID)
	r.Keywords = true
	h.Conversations.Texts[r.MessageID] = "the release is out"
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 1 || l.Items[0].Source != notify.SourceKeyword {
		t.Errorf("ada got %+v, want one keyword notification", l.Items)
	}
	if l := h.List(eve); len(l.Items) != 0 {
		t.Errorf("eve, no member, got %+v", l.Items)
	}
	if l := h.List(dan); len(l.Items) != 0 {
		t.Errorf("dan, disabled, got %+v", l.Items)
	}
	if h.Conversations.Listed != 0 {
		t.Errorf("the member list of a large conversation was read %d times", h.Conversations.Listed)
	}
}

// Past the first probe both sides are counted again before one is
// chosen: a channel of 300 in a workspace where 100 people have keywords
// starts from those 100, not from its 300 members.
func TestKeywordsInAMidSizedConversationTakeTheSmallerSide(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	members := []uuid.UUID{adaID, bobID}
	for range 298 {
		members = append(members, uuid.NewV7())
	}
	c := h.Channel(members...)
	change := preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{"release"}, TimeZone: "Europe/Vienna"}
	h.Update(ada, change)
	for range 99 {
		eve, _ := h.Person()
		h.Update(eve, change)
	}

	r := h.Message(c, bobID)
	r.Keywords = true
	h.Conversations.Texts[r.MessageID] = "the release is out"
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 1 || l.Items[0].Source != notify.SourceKeyword {
		t.Errorf("ada got %+v, want one keyword notification", l.Items)
	}
	if h.Conversations.Listed != 0 {
		t.Errorf("the member list was read %d times, though fewer people have keywords than are members", h.Conversations.Listed)
	}
}

// A message whose conversation is gone, or that has none, is delivered
// and matches nobody's keyword.
func TestAMessageOfAGoneConversationMatchesNoKeyword(t *testing.T) {
	h := notifytest.NewHarness(t)
	eve, _ := h.Person()
	_, bobID := h.Person()
	h.Update(eve, preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{"release"}, TimeZone: "Europe/Vienna"})
	for _, channel := range []uuid.UUID{uuid.NewV7(), {}} { // one that existed, and none
		r := h.Message(channel, bobID)
		r.Keywords = true
		h.Conversations.Texts[r.MessageID] = "the release is out"
		h.Deliver(r)
	}
	if l := h.List(eve); len(l.Items) != 0 {
		t.Errorf("eve got %+v for messages of no conversation", l.Items)
	}
}

// Most readings find nothing unread; the relay delivers them one after
// another, so they cost a lookup and no transaction. One with something
// unread in the thread still reads it.
func TestAReadingWithNothingUnreadOpensNoTransaction(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c, other := h.Channel(adaID, bobID), h.Channel(adaID, bobID)
	r := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	reply := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	reply.ThreadRootID = r.MessageID
	h.Deliver(reply)
	before := h.Store.Transactions()

	h.Deliver(notify.Seen{UserID: adaID, ChannelID: other, UpTo: uuid.Max()})
	h.Deliver(notify.Seen{UserID: bobID, ChannelID: c, UpTo: uuid.Max()})
	if got := h.Store.Transactions() - before; got != 0 {
		t.Errorf("%d transactions for readings with nothing unread, want none", got)
	}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, ThreadRootID: r.MessageID, UpTo: uuid.Max()})
	if got := h.List(ada).Unread; got != 0 {
		t.Errorf("unread after reading the thread = %d, want 0", got)
	}
}

func TestReadingAConversationReadsItsNotificationsButNotThoseInThreads(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	first := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	reply := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	reply.ThreadRootID = first.MessageID
	later := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	for _, r := range []notify.Request{first, reply, later} {
		h.Deliver(r)
	}
	h.Store.Events()

	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, UpTo: reply.MessageID})
	if got := h.List(ada).Unread; got != 2 {
		t.Errorf("unread after reading up to the reply = %d, want 2 (the reply and the later message)", got)
	}
	if events := h.Store.Events(); len(events) != 1 || events[0].Type != notify.NotificationsRead {
		t.Errorf("events = %+v, want notifications.read", events)
	}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, ThreadRootID: first.MessageID, UpTo: reply.MessageID})
	if got := h.List(ada).Unread; got != 1 {
		t.Errorf("unread after reading the thread up to the reply = %d, want 1", got)
	}
	if err := h.Inbox.MarkAllRead(ada, notify.Filter{ThreadRootID: first.MessageID}); err != nil {
		t.Fatal(err)
	}
	if got := h.List(ada).Unread; got != 1 {
		t.Errorf("unread after reading the thread = %d, want 1", got)
	}
}

// The conversation open in front of the person moves the read position as
// a message arrives, and chat's Seen may be delivered before the request
// about the message: the notification then starts read, in the channel
// and in a thread, and only for who read that far.
func TestANotificationAboutAMessageReadAlreadyStartsRead(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(adaID, bobID, uuid.NewV7())
	r := h.Message(c, h.Conversations.MembersOf[c][2], notify.Recipient{UserID: adaID, Source: notify.SourceMention},
		notify.Recipient{UserID: bobID, Source: notify.SourceMention})
	h.Conversations.ReadTo[c] = map[uuid.UUID]uuid.UUID{adaID: r.MessageID}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, UpTo: r.MessageID})
	h.Deliver(r)
	if got := h.List(ada).Unread; got != 0 {
		t.Errorf("read already: %d unread", got)
	}
	if got := h.List(bob).Unread; got != 1 {
		t.Errorf("not read yet: %d unread", got)
	}
	reply := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	reply.ThreadRootID = r.MessageID
	h.Conversations.ReadTo[r.MessageID] = map[uuid.UUID]uuid.UUID{adaID: reply.MessageID}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, ThreadRootID: r.MessageID, UpTo: reply.MessageID})
	h.Deliver(reply)
	if got := h.List(ada).Unread; got != 0 {
		t.Errorf("a reply read in its thread already: %d unread", got)
	}
}

// With several relays, chat's Seen may be delivered after notify asked
// how far the person read and before the notification was stored, and
// find nothing; notify asks again after storing it.
func TestAMessageReadWhileItsNotificationIsStoredEndsRead(t *testing.T) {
	for _, thread := range []bool{false, true} {
		h := notifytest.NewHarness(t)
		ada, adaID := h.Person()
		_, bobID := h.Person()
		c := h.Channel(adaID, bobID)
		r := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
		place, seen := c, notify.Seen{UserID: adaID, ChannelID: c, UpTo: r.MessageID}
		if thread {
			r.ThreadRootID = uuid.NewV7()
			place, seen.ThreadRootID = r.ThreadRootID, r.ThreadRootID
		}
		h.Conversations.AfterReadStates = func() {
			h.Conversations.AfterReadStates = nil
			h.Conversations.ReadTo[place] = map[uuid.UUID]uuid.UUID{adaID: r.MessageID}
			h.Deliver(seen)
		}
		h.Deliver(r)
		if l := h.List(ada); len(l.Items) != 1 || l.Unread != 0 {
			t.Errorf("thread %v: %d notifications, %d unread; want 1 read", thread, len(l.Items), l.Unread)
		}
	}
}

// A notification about a subject (a reminder, an action item) is about
// that, and an answer waiting for a confirmation waits for the person:
// reading their message marks none of them read, before their delivery or
// after.
func TestReadingLeavesTasksAndWaitingAnswersUnread(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	assistant := uuid.NewV7()
	c := h.Channel(adaID, assistant)
	m := uuid.NewV7()
	h.Conversations.ReadTo[c] = map[uuid.UUID]uuid.UUID{adaID: uuid.Max()}
	for _, source := range []notify.Source{"reminder", "actionItem", "assistant"} {
		r := h.Message(c, assistant, notify.Recipient{UserID: adaID, Source: source})
		r.MessageID = m
		if source == "assistant" {
			r.Answer = notify.AnswerWaiting
		} else {
			r.Subject = notify.Subject{Kind: string(source), ID: uuid.NewV7()}
		}
		h.Deliver(r)
	}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, UpTo: uuid.Max()})
	if got := h.List(ada).Unread; got != 3 {
		t.Errorf("%d unread, want 3", got)
	}
}

func TestDeliverRefusesAnUnknownMessage(t *testing.T) {
	h := notifytest.NewHarness(t)
	if err := h.Deliveries.Deliver(t.Context(), "notify.unknown", []byte(`{}`)); err == nil {
		t.Error("an unknown message type was accepted")
	}
	if err := h.Deliveries.Deliver(t.Context(), notify.RequestType, []byte(`{`)); err == nil {
		t.Error("a broken payload was accepted")
	}
}

// Membership and accounts are checked at delivery, whatever the source:
// someone who left or was removed after the post, a disabled account, and
// a reader of a public channel who is no member are not told.
func TestOnlyMembersWithEnabledAccountsAreTold(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	removed, removedID := h.Person()
	disabled, disabledID := h.Person()
	reader, readerID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, removedID, disabledID, bobID)
	for _, ctx := range []context.Context{ada, removed, disabled, reader} {
		h.Update(ctx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{"deploy"}, TimeZone: "UTC"})
	}
	h.Conversations.MembersOf[c] = []uuid.UUID{adaID, disabledID, bobID} // removed left after the post
	h.Conversations.Disabled[disabledID] = true
	for _, source := range []notify.Source{"assistant", notify.SourceMention, "reminder"} {
		var rs []notify.Recipient
		for _, id := range []uuid.UUID{adaID, removedID, disabledID, readerID} {
			rs = append(rs, notify.Recipient{UserID: id, Source: source})
		}
		h.Deliver(h.Message(c, bobID, rs...))
	}
	keyword := h.Message(c, bobID)
	keyword.Keywords = true
	h.Conversations.Texts[keyword.MessageID] = "deploy now"
	h.Deliver(keyword)
	h.Deliver(h.Message(uuid.UUID{}, uuid.UUID{}, notify.Recipient{UserID: disabledID, Source: "reminder"}))

	for _, n := range h.Store.All() {
		if n.RecipientID != adaID {
			t.Errorf("%s notification reached %v, who may not hear of the conversation", n.Source, n.RecipientID)
		}
	}
	if got := len(h.List(ada).Items); got != 4 {
		t.Errorf("ada got %d notifications, want 4", got)
	}
}

// A deleted message's notifications and a person's about a conversation
// they left are marked read, and each person whose list changed is told.
func TestNotificationsThatLeadNowhereAreMarkedRead(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	deleted := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	kept := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	h.Deliver(deleted)
	h.Deliver(kept)
	h.Store.Events()
	h.Deliver(notify.Gone{MessageID: deleted.MessageID})
	if l := h.List(ada); l.Unread != 1 || l.Items[0].MessageID != kept.MessageID {
		t.Fatalf("after the delete: %+v, want the other one unread", l)
	}
	h.Deliver(notify.Gone{UserID: adaID, ChannelID: c})
	if l := h.List(ada); l.Unread != 0 {
		t.Errorf("after leaving: %d unread", l.Unread)
	}
	// A settled reminder: only that request's notification, only Ada's.
	done := notify.Request{ID: uuid.NewV7(), Recipients: []notify.Recipient{{UserID: adaID, Source: "reminder"}}}
	waiting := notify.Request{ID: uuid.NewV7(), Recipients: done.Recipients}
	h.Deliver(done)
	h.Deliver(waiting)
	h.Deliver(notify.Gone{UserID: bobID, RequestID: done.ID})
	h.Deliver(notify.Gone{UserID: adaID, RequestID: done.ID})
	if l := h.List(ada); l.Unread != 1 || l.Items[0].RequestID != waiting.ID {
		t.Errorf("after the reminder is done: %+v, want the other one unread", l)
	}
	reads := 0
	for _, e := range h.Store.Events() {
		if e.Type == notify.NotificationsRead && e.Topic == notify.UserTopic(adaID) {
			reads++
		}
	}
	if reads != 3 {
		t.Errorf("%d reads told to ada, want 3", reads)
	}
}

// Someone a request skips (another request tells them of their mention) is
// told nothing by it, neither as named nor for a keyword.
func TestARequestTellsNobodyItSkips(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	h.Update(ada, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{"release"}, TimeZone: "UTC"})
	r := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceDirect})
	r.Keywords, r.Skip = true, []uuid.UUID{adaID}
	h.Conversations.Texts[r.MessageID] = "the release"
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 0 {
		t.Errorf("ada got %+v, want nothing from a request that skips her", l.Items)
	}
}

// A notification of a conversation without a message, as an observer's
// pause, reaches only who may read it, members or not; one that tells
// the person of their own removal (Request.Removed) reaches them though
// they may no longer read it, while their account is enabled. Told, which
// a push asks, holds the same.
func TestNewsOfAConversationReachesOnlyWhoMayReadItButARemoval(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	reader, readerID := h.Person()
	_, disabledID := h.Person()
	_, bobID := h.Person()
	private, public := h.Channel(bobID), h.Channel(bobID)
	h.Conversations.Public[public] = true
	h.Conversations.Disabled[disabledID] = true
	for _, c := range []uuid.UUID{private, public} {
		h.Deliver(notify.Request{ID: uuid.NewV7(), ChannelID: c, ActorID: bobID, Recipients: []notify.Recipient{
			{UserID: readerID, Source: "observerPaused"},
		}})
	}
	if l := h.List(reader); len(l.Items) != 1 || l.Items[0].ChannelID != public {
		t.Errorf("the pause reached %+v, want only the public channel's, which she may read", l.Items)
	}
	removal := notify.Request{ID: uuid.NewV7(), ChannelID: private, Removed: true, Subject: notify.Subject{Kind: "group", ID: uuid.NewV7()},
		Recipients: []notify.Recipient{{UserID: adaID, Source: "groupLeft"}, {UserID: disabledID, Source: "groupLeft"}}}
	h.Deliver(removal)
	l := h.List(ada)
	if len(l.Items) != 1 || l.Items[0].Source != "groupLeft" || !l.Items[0].Removed {
		t.Fatalf("ada got %+v, want the news that she was taken out", l.Items)
	}
	for _, n := range h.Store.All() {
		if n.RecipientID == disabledID {
			t.Errorf("a disabled account was told: %+v", n)
		}
	}
	if told, err := h.Deliveries.Told(t.Context(), l.Items[0]); err != nil || !told {
		t.Errorf("told of her removal: %v, %v", told, err)
	}
	notice := l.Items[0]
	notice.Removed = false
	if told, err := h.Deliveries.Told(t.Context(), notice); err != nil || told {
		t.Errorf("told of a private channel she may not read: %v, %v", told, err)
	}
}

// A notification about a subject, as an open action item, outlives its
// deleted message: it stays unread until its producer ends it by request
// id.
func TestNewsAboutASubjectOutlivesItsDeletedMessage(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	item := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: "actionItem"})
	item.Subject = notify.Subject{Kind: "actionItem", ID: uuid.NewV7()}
	h.Deliver(item)
	h.Deliver(notify.Gone{MessageID: item.MessageID})
	if l := h.List(ada); l.Unread != 1 || l.Items[0].Source != "actionItem" {
		t.Fatalf("after the message was deleted: %+v, want the action item unread", l)
	}
	h.Deliver(notify.Gone{UserID: adaID, RequestID: item.ID})
	if l := h.List(ada); l.Unread != 0 {
		t.Errorf("after the item ended: %d unread", l.Unread)
	}
}

// A direct message and a thread reply keep no notification: chat's read
// positions say what of them is unread. Each tells its person with
// message.alerted, unless they read it already.
func TestADirectMessageOrThreadReplyAlertsWithoutANotification(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	direct := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceDirect})
	h.Deliver(direct)
	reply := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceThreadReply})
	reply.ThreadRootID = direct.MessageID
	h.Deliver(reply)
	if l := h.List(ada); len(l.Items) != 0 {
		t.Errorf("stored %+v, want no notification", l.Items)
	}
	want := []notify.Event{notify.Alerted(notify.Notification{RecipientID: adaID, ChannelID: c, MessageID: direct.MessageID}),
		notify.Alerted(notify.Notification{RecipientID: adaID, ChannelID: c, MessageID: reply.MessageID, ThreadRootID: direct.MessageID})}
	if events := h.Store.Events(); !slices.Equal(events, want) {
		t.Errorf("events = %+v, want %+v", events, want)
	}
	read := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceDirect})
	h.Conversations.ReadTo[c] = map[uuid.UUID]uuid.UUID{adaID: read.MessageID}
	h.Deliver(read)
	if events := h.Store.Events(); len(events) != 0 {
		t.Errorf("a message read already alerted: %+v", events)
	}
}

// The relay delivers a request again when the check after the commit
// failed: the notification the first attempt stored unread is marked read
// on the next, though that one finds it stored already.
func TestARequestDeliveredAgainMarksWhatWasReadMeanwhile(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	r := h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	h.Deliver(r)
	h.Conversations.ReadTo[c] = map[uuid.UUID]uuid.UUID{adaID: r.MessageID} // its Seen went before
	h.Deliver(r)
	if l := h.List(ada); len(l.Items) != 1 || l.Unread != 0 {
		t.Errorf("%d notifications, %d unread; want 1 read", len(l.Items), l.Unread)
	}
}

// An assistant's answer is news from its close (Request.NewsAt): a reading
// of the conversation before then, delivered late, leaves its mention
// unread; one after the close marks it.
func TestAReadingBeforeAnAnswerClosedLeavesItsNotificationUnread(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, botID := h.Person()
	c := h.Channel(adaID, botID)
	closed := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	r := h.Message(c, botID, notify.Recipient{UserID: adaID, Source: notify.SourceMention})
	r.NewsAt = closed
	h.Deliver(r)
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, UpTo: r.MessageID, At: closed.Add(-time.Second)})
	if l := h.List(ada); l.Unread != 1 {
		t.Fatalf("%d unread after a reading before the close, want 1", l.Unread)
	}
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: c, UpTo: r.MessageID, At: closed.Add(time.Second)})
	if l := h.List(ada); l.Unread != 0 {
		t.Errorf("%d unread after a reading after the close, want 0", l.Unread)
	}
}

// A request's link that is no plain path of the web app is refused: the
// notification goes without it, so its push opens the inbox.
func TestALinkToAnotherHostIsRefused(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	for _, link := range []string{"//evil.example", "/reminders"} {
		h.Deliver(notify.Request{ID: uuid.NewV7(), Link: link, Recipients: []notify.Recipient{{UserID: adaID, Source: "reminder"}}})
	}
	links := map[string]bool{}
	for _, n := range h.List(ada).Items {
		links[n.Link] = true
	}
	if len(links) != 2 || !links[""] || !links["/reminders"] {
		t.Errorf("links %v, want the refused one empty and /reminders kept", links)
	}
}
