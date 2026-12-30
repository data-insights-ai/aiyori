// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

func TestInboxGathersWhatNeedsThePerson(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	general, muted, direct := h.Channel(adaID, bobID), h.Channel(adaID, bobID), h.Channel(adaID, bobID)
	if _, err := h.Preferences.SetChannel(ada, notify.ChannelSettings{ChannelID: muted, Muted: true}); err != nil {
		t.Fatal(err)
	}
	h.Conversations.Pending = []notify.Conversation{
		{ChannelID: general, Unread: 3, LastMessageAt: h.Now.Add(-time.Hour)},
		{ChannelID: muted, Unread: 1, LastMessageAt: h.Now},
		{ChannelID: direct, Direct: true, Unread: 2, LastMessageAt: h.Now},
	}
	followed := uuid.NewV7()
	h.Conversations.Threads = []notify.Thread{{ChannelID: general, RootID: followed, Unread: 4, LastReplyAt: h.Now.Add(-2 * time.Hour)}}
	reply := h.Message(general, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceThreadReply})
	reply.ThreadRootID = followed
	h.Deliver(reply)
	h.Deliver(h.Message(general, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	h.Deliver(h.Message(direct, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceDirect}))
	h.Deliver(h.Message(general, uuid.UUID{}, notify.Recipient{UserID: adaID, Source: "reminder"}))
	h.Deliver(h.Message(general, uuid.UUID{}, notify.Recipient{UserID: adaID, Source: "groupJoined"}))

	in, err := h.Inbox.Inbox(ada)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Channels) != 1 || in.Channels[0].ChannelID != general || len(in.Direct) != 1 {
		t.Errorf("conversations: channels %+v, direct %+v; want general and the direct one, not the muted", in.Channels, in.Direct)
	}
	if l, err := h.Inbox.Notifications(ada, uuid.UUID{}, true, 0); err != nil || l.Unread != 3 {
		t.Errorf("unread notifications = %+v, %v; want the mention, the reminder and the group's, no direct message or reply", l, err)
	}
	if len(in.Mentions) != 1 || len(in.Notifications) != 2 {
		t.Errorf("mentions %d, others %d; want the mention, and the reminder and the group's apart", len(in.Mentions), len(in.Notifications))
	}
	if len(in.Threads) != 1 || in.Threads[0].ThreadRootID != followed || in.Threads[0].Unread != 4 {
		t.Errorf("threads = %+v, want the followed thread with its four unread replies, once", in.Threads)
	}
	open, err := h.Inbox.OpenItems(ada)
	if err != nil || open != 5 {
		t.Errorf("%d open items, %v; want the direct one, the mention, the thread, the reminder and the group's", open, err)
	}
}

// The number for the app's icon counts one page of threads, as the web app
// does (inboxItems.test.ts).
func TestOpenItemsCountsOnePageOfThreads(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	general := h.Channel(adaID)
	for range 51 {
		h.Conversations.Threads = append(h.Conversations.Threads, notify.Thread{ChannelID: general, RootID: uuid.NewV7(), Unread: 1, LastReplyAt: h.Now})
	}
	open, err := h.Inbox.OpenItems(ada)
	if err != nil || open != 50 {
		t.Errorf("%d open items, %v; want 50", open, err)
	}
}

func TestNotificationsArePagedAndOnlyTheRecipientReadsThem(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	for range 3 {
		h.Deliver(h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	}
	first, err := h.Inbox.Notifications(ada, uuid.UUID{}, false, 2)
	if err != nil || len(first.Items) != 2 || first.Next == (uuid.UUID{}) || first.Unread != 3 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if err := h.Inbox.MarkRead(bob, first.Items[0].ID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("bob marking ada's notification = %v, want not found", err)
	}
	if err := h.Inbox.MarkRead(ada, first.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	rest, _ := h.Inbox.Notifications(ada, first.Next, false, 2)
	unread, _ := h.Inbox.Notifications(ada, uuid.UUID{}, true, 0)
	if len(rest.Items) != 1 || rest.Next != (uuid.UUID{}) || len(unread.Items) != 2 || unread.Unread != 2 {
		t.Errorf("rest %d (next %v), unread %d/%d; want 1, none, 2/2", len(rest.Items), rest.Next, len(unread.Items), unread.Unread)
	}
	if err := h.Inbox.MarkAllRead(ada, notify.Filter{}); err != nil {
		t.Fatal(err)
	}
	if got := h.List(ada).Unread; got != 0 {
		t.Errorf("unread after marking all = %d", got)
	}
}

func TestAWaitingAnswerStaysInTheInboxUntilItGoesOn(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	general := h.Channel(adaID)
	assistantID, root := uuid.NewV7(), uuid.NewV7()
	waiting := h.Message(general, assistantID, notify.Recipient{UserID: adaID, Source: "assistant"})
	waiting.ThreadRootID, waiting.Answer = root, notify.AnswerWaiting
	h.Deliver(waiting)
	failed := h.Message(general, assistantID, notify.Recipient{UserID: adaID, Source: "assistant"})
	failed.ThreadRootID, failed.Answer = root, notify.AnswerFailed
	h.Deliver(failed)
	// Reading the thread reads the failed news, not the waiting one: it
	// needs ada until she decides.
	h.Deliver(notify.Seen{UserID: adaID, ChannelID: general, ThreadRootID: root, UpTo: uuid.Max()})
	in, err := h.Inbox.Inbox(ada)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Notifications) != 1 || in.Notifications[0].Answer != notify.AnswerWaiting || in.Notifications[0].MessageID != waiting.MessageID {
		t.Fatalf("notifications %+v", in.Notifications)
	}
	h.Deliver(notify.Gone{MessageID: waiting.MessageID})
	if in, _ := h.Inbox.Inbox(ada); len(in.Notifications) != 0 {
		t.Errorf("notifications after going on %+v", in.Notifications)
	}
}
