// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestRepliersAndTheRootsAuthorFollowAThread(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	carol, carolID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, ctx := range []context.Context{bob, carol} {
		h.Channels.Join(ctx, c.ID) //nolint:errcheck // the replies below need it
	}
	root := h.Post(ada, c.ID, "Release on Friday?")
	if _, ok := h.Store.ThreadReadPosition(root.ID, adaID); ok {
		t.Error("a message without replies is followed")
	}
	first := h.Reply(bob, root, "Yes", false)
	if read, ok := h.Store.ThreadReadPosition(root.ID, bobID); !ok || read != first.ID {
		t.Errorf("the replier: %v %v", read, ok)
	}
	if _, ok := h.Store.ThreadReadPosition(root.ID, carolID); ok {
		t.Error("someone who only reads follows")
	}

	h.Reply(bob, root, "Or Monday", false)
	threads := h.threads(ada)
	if len(threads) != 1 || threads[0].Root.ID != root.ID || threads[0].Unread != 2 || threads[0].Root.Markdown != "Release on Friday?" {
		t.Fatalf("ada's threads: %+v", threads)
	}
	if got := h.threads(bob); len(got) != 1 || got[0].Unread != 0 {
		t.Errorf("bob's own replies are unread: %+v", got)
	}
	if got := h.threads(carol); len(got) != 0 {
		t.Errorf("carol follows %+v", got)
	}

	if err := h.service.MarkThreadRead(ada, root.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.threads(ada); got[0].Unread != 1 {
		t.Errorf("after reading the first reply: %+v", got)
	}
}

func TestAThreadReadPositionMovesForwardOnly(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the replies below need it
	root := h.Post(ada, c.ID, "root")
	first := h.Reply(bob, root, "one", false)
	second := h.Reply(bob, root, "two", false)
	h.Store.Events()

	if err := h.service.MarkThreadRead(ada, root.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := chattest.Topics(h.Store.Events()); len(got) != 1 || got[0] != "thread.read "+chat.UserTopic(adaID) {
		t.Errorf("events: %v", got)
	}
	if err := h.service.MarkThreadRead(ada, root.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if read, _ := h.Store.ThreadReadPosition(root.ID, adaID); read != second.ID {
		t.Errorf("moved back to %v", read)
	}
	if got := h.Store.Events(); len(got) != 0 {
		t.Errorf("an unchanged position tells %v", chattest.Topics(got))
	}
}

func TestMarkingAThreadReadNeedsOneOfItsReplies(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	visitor, visitorID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	other := h.Post(ada, c.ID, "other")
	reply := h.Reply(ada, root, "reply", false)
	for name, id := range map[string]uuid.UUID{"the root": root.ID, "another message": other.ID, "no message": uuid.NewV7()} {
		if err := h.service.MarkThreadRead(ada, root.ID, id); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := h.service.MarkThreadRead(ada, reply.ID, reply.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply's thread: %v", err)
	}
	// A reader who follows nothing marks nothing, and follows nothing after.
	if err := h.service.MarkThreadRead(visitor, root.ID, reply.ID); err != nil {
		t.Errorf("a reader: %v", err)
	}
	if _, ok := h.Store.ThreadReadPosition(root.ID, visitorID); ok {
		t.Error("reading made the reader follow")
	}
}

func TestThreadsOfAChannelOneLeftDisappear(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	h.Channels.AddMember(ada, c.ID, bobID) //nolint:errcheck // the reply below needs it
	root := h.Post(ada, c.ID, "root")
	h.Reply(bob, root, "reply", false)
	if got := h.threads(bob); len(got) != 1 {
		t.Fatalf("bob's threads: %+v", got)
	}
	if err := h.Channels.RemoveMember(bob, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if got := h.threads(bob); len(got) != 0 {
		t.Errorf("after leaving: %+v", got)
	}
}

func TestThreadsPageByTheirNewestReply(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	older := h.Post(ada, c.ID, "older")
	newer := h.Post(ada, c.ID, "newer")
	h.Reply(ada, newer, "first", false)
	h.Reply(ada, older, "latest", false)

	page, err := h.service.MyThreads(ada, uuid.UUID{}, 1, false)
	if err != nil || len(page.Items) != 1 || page.Items[0].Root.ID != older.ID {
		t.Fatalf("first page: %+v, %v", page.Items, err)
	}
	next, err := h.service.MyThreads(ada, page.Next, 1, false)
	if err != nil || len(next.Items) != 1 || next.Items[0].Root.ID != newer.ID || next.Next != (uuid.UUID{}) {
		t.Errorf("second page: %+v, %v", next, err)
	}
}

func (h *harness) threads(ctx context.Context) []reading.FollowedThreadView {
	h.T.Helper()
	page, err := h.service.MyThreads(ctx, uuid.UUID{}, 0, false)
	if err != nil {
		h.T.Fatal(err)
	}
	return page.Items
}

func TestWhoAThreadMentionsFollowsIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	carol, carolID := h.Member()
	_, danID := h.Member()
	eve, eveID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, ctx := range []context.Context{bob, carol, eve} {
		h.Channels.Join(ctx, c.ID) //nolint:errcheck // the posts below need it
	}
	root := h.Post(ada, c.ID, "Plan for Friday, "+chattest.Mention(danID))
	h.Reply(bob, root, "Carol, can you check? "+chattest.Mention(carolID), false)
	h.Reply(bob, root, "Everyone: <@channel>", false)

	if read, ok := h.Store.ThreadReadPosition(root.ID, carolID); !ok || read != (uuid.UUID{}) {
		t.Errorf("carol, mentioned in a reply: %v %v", read, ok)
	}
	if _, ok := h.Store.ThreadReadPosition(root.ID, danID); !ok {
		t.Error("dan, mentioned in the first message, does not follow")
	}
	if got := h.threads(carol); len(got) != 1 || got[0].Unread != 2 {
		t.Errorf("carol's threads: %+v", got)
	}
	// A mention of the whole channel makes no member follow.
	if _, ok := h.Store.ThreadReadPosition(root.ID, eveID); ok {
		t.Error("a broadcast made someone follow")
	}
}

// Marking every thread read reads each followed thread to its newest
// reply, a key's only in its channels; someone else's threads stay as they
// were.
func TestMarkAllThreadsReadReadsEveryFollowedThread(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the replies below need it
	elsewhere := h.Channel(ada, "random", chat.KindPublic)
	h.Channels.Join(bob, elsewhere.ID) //nolint:errcheck // the reply below needs it
	h.Reply(bob, h.Post(ada, elsewhere.ID, "Coffee?"), "Later", false)
	for _, text := range []string{"Release on Friday?", "Lunch?"} {
		root := h.Post(ada, c.ID, text)
		h.Reply(bob, root, "Yes", false)
		h.Reply(bob, root, "Or Monday", false)
	}
	other := h.Post(bob, c.ID, "Bob's own")
	h.Reply(bob, other, "Sure", false)
	h.Reply(ada, other, "Hm", false)
	if got := h.threads(ada); len(got) != 4 {
		t.Fatalf("ada follows %+v", got)
	}

	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember, Channels: []uuid.UUID{c.ID}})
	if err := h.service.MarkAllThreadsRead(key); err != nil {
		t.Fatal(err)
	}
	for _, th := range h.threads(ada) {
		if want := th.Root.ChannelID == elsewhere.ID; (th.Unread != 0) != want {
			t.Errorf("unread %d in %v after the key's call", th.Unread, th.Root.ChannelID)
		}
	}
	unread := 0
	for _, th := range h.threads(bob) {
		unread += th.Unread
	}
	if unread != 1 {
		t.Errorf("bob's unread replies: %d, want ada's one", unread)
	}
}

func TestUnreadThreadsListsOnlyThoseWithUnreadReplies(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the replies below need it
	read, older, newer := h.Post(ada, c.ID, "read"), h.Post(ada, c.ID, "older"), h.Post(ada, c.ID, "newer")
	seen := h.Reply(bob, read, "seen", false)
	if err := h.service.MarkThreadRead(ada, read.ID, seen.ID); err != nil {
		t.Fatal(err)
	}
	h.Reply(bob, newer, "one", false)
	h.Now = h.Now.Add(time.Minute)
	latest := h.Reply(bob, newer, "two", false)
	h.Reply(bob, older, "three", false)

	got, err := h.service.UnreadThreads(ada, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("unread threads: %+v, %v", got, err)
	}
	if got[0].Root.ID != older.ID || got[1].Root.ID != newer.ID || got[1].Root.ChannelID != c.ID {
		t.Errorf("not by newest reply: %+v", got)
	}
	if got[1].Unread != 2 || got[1].LastReplyID != latest.ID || !got[1].LastReplyAt.Equal(latest.CreatedAt) {
		t.Errorf("newer's thread: %+v", got[1])
	}
	if err := h.Messages.Delete(bob, latest.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = h.service.UnreadThreads(ada, 10)
	if len(got) != 2 || got[1].LastReplyID != latest.ID || !got[1].LastReplyAt.Before(latest.CreatedAt) || got[1].Unread != 1 {
		t.Errorf("after the newest reply was deleted: %+v", got)
	}
	if got, _ := h.service.UnreadThreads(ada, 1); len(got) != 1 {
		t.Errorf("past the limit: %+v", got)
	}
	if got, _ := h.service.UnreadThreads(bob, 10); len(got) != 0 {
		t.Errorf("bob's own replies: %+v", got)
	}
}
