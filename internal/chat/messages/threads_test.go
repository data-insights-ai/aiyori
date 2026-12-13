// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAThreadKeepsItsRepliesOutOfTheChannel(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the posts below need it
	root := h.Post(ada, c.ID, "Release on Friday?")

	h.Now = h.Now.Add(time.Minute)
	first := h.Reply(bob, root, "Yes", false)
	h.Now = h.Now.Add(time.Minute)
	shared := h.Reply(ada, root, "Friday it is", true)
	if first.ThreadRootID != root.ID || !shared.AlsoInChannel {
		t.Errorf("replies: %+v %+v", first.Message, shared.Message)
	}

	page, err := h.History.Messages(bob, c.ID, uuid.UUID{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := chattest.Texts(page.Items); !slices.Equal(got, []string{"Friday it is", "Release on Friday?"}) {
		t.Errorf("channel shows %v", got)
	}
	if th := page.Items[1].Thread; th.Replies != 2 || !th.LastReplyAt.Equal(h.Now) {
		t.Errorf("thread of the root: %+v", th)
	}

	replies, err := h.History.Replies(bob, root.ID, uuid.UUID{}, 1)
	if err != nil || len(replies.Items) != 1 || replies.Items[0].Markdown != "Friday it is" {
		t.Fatalf("first page of replies: %+v, %v", replies.Items, err)
	}
	older, _ := h.History.Replies(bob, root.ID, replies.Next, 1)
	if got := chattest.Texts(older.Items); !slices.Equal(got, []string{"Yes"}) || older.Next != (uuid.UUID{}) {
		t.Errorf("older replies: %v", got)
	}

	h.Messages.Delete(bob, first.ID) //nolint:errcheck // the count shows it
	if m, err := h.Service.Message(bob, root.ID); err != nil || m.Thread.Replies != 1 {
		t.Errorf("after deleting a reply: %+v, %v", m.Thread, err)
	}
}

func TestARepliesOnlyToARootOfItsChannel(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	other := h.Channel(ada, "random", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	reply := h.Reply(ada, root, "reply", false)
	gone := h.Post(ada, c.ID, "gone")
	h.Messages.Delete(ada, gone.ID) //nolint:errcheck // the post below shows it

	for name, in := range map[string]chat.NewMessage{
		"another channel's message": {Markdown: "x", ThreadRootID: h.Post(ada, other.ID, "elsewhere").ID},
		"a reply":                   {Markdown: "x", ThreadRootID: reply.ID},
		"a deleted message":         {Markdown: "x", ThreadRootID: gone.ID},
		"no message":                {Markdown: "x", ThreadRootID: uuid.NewV7()},
		"the channel only":          {Markdown: "x", AlsoInChannel: true},
	} {
		if _, err := h.Messages.Post(ada, c.ID, in); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.History.Replies(ada, reply.ID, uuid.UUID{}, 0); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("replies of a reply: %v", err)
	}
}

func TestAThreadOfAPrivateChannelStaysPrivate(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	eve, _ := h.Member()
	c := h.Channel(ada, "hr", chat.KindPrivate)
	root := h.Post(ada, c.ID, "root")
	if _, err := h.History.Replies(eve, root.ID, uuid.UUID{}, 0); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider reads the thread: %v", err)
	}
	if _, err := h.Service.Message(eve, root.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider reads the message: %v", err)
	}
}

func TestUnreadCountsMessagesFromOthersAfterTheReadPosition(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the posts below need it
	first := h.Post(bob, c.ID, "one")
	second := h.Post(bob, c.ID, "two")
	h.Post(ada, c.ID, "mine")
	h.Reply(bob, first, "in the thread only", false)

	if got := unread(t, h, ada); !got {
		t.Errorf("before reading: unread %v", got)
	}
	if err := h.Reading.MarkRead(ada, c.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Reading.MarkRead(ada, c.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := unread(t, h, ada); got {
		t.Errorf("after reading, and an older position: unread %v", got)
	}
	other := h.Channel(bob, "random", chat.KindPublic)
	if err := h.Reading.MarkRead(ada, other.ID, second.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("read a channel one is not in: %v", err)
	}
	if err := h.Reading.MarkRead(bob, other.ID, second.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("read another channel's message: %v", err)
	}
}

func unread(t *testing.T, h *chattest.Stack, ctx context.Context) bool {
	t.Helper()
	page, err := h.Channels.MyChannels(ctx, uuid.UUID{}, 0, nil)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("my channels: %v", err)
	}
	return page.Items[0].Unread
}

func TestAReadPositionIsAMessageShownInTheChannel(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	hidden := h.Reply(ada, root, "only in the thread", false)
	shared := h.Reply(ada, root, "in the channel too", true)
	if err := h.Reading.MarkRead(ada, c.ID, hidden.ID); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply only in its thread: %v", err)
	}
	if err := h.Reading.MarkRead(ada, c.ID, shared.ID); err != nil {
		t.Errorf("a reply also in the channel: %v", err)
	}
}

func TestANewMemberHasReadWhatCameBefore(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	shown := h.Post(ada, c.ID, "before Bob")
	h.Reply(ada, shown, "only in the thread", false)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the read position shows it
	if got := h.Store.ReadPosition(c.ID, bobID); got != shown.ID {
		t.Errorf("read position %v, want the newest message the channel shows %v", got, shown.ID)
	}
	if got := unread(t, h, bob); got {
		t.Errorf("after joining: unread %v", got)
	}
	h.Post(ada, c.ID, "after Bob")
	if got := unread(t, h, bob); !got {
		t.Errorf("after a new message: unread %v", got)
	}
	carol, _ := h.Member()
	team := h.Channel(carol, "team", chat.KindPrivate)
	h.Post(carol, team.ID, "before Bob")
	h.Channels.AddMember(carol, team.ID, bobID) //nolint:errcheck // the count shows it
	page, _ := h.Channels.MyChannels(bob, uuid.UUID{}, 0, nil)
	for _, v := range page.Items {
		if v.Unread != map[uuid.UUID]bool{c.ID: true, team.ID: false}[v.ID] {
			t.Errorf("%s: unread %v", v.Name, v.Unread)
		}
	}
}

// Several messages are read at once, each as Message reads it: those the
// caller cannot read come back as unavailable, and do not fail the rest.
func TestMessagesByIDReadsWhatTheCallerMayAndNamesTheRest(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	random := h.Channel(ada, "random", chat.KindPublic)
	private := h.Channel(ada, "plans", chat.KindPrivate)
	first, second := h.Post(ada, general.ID, "first"), h.Post(ada, random.ID, "second")
	secret, missing := h.Post(ada, private.ID, "secret"), uuid.NewV7()

	views, unavailable, err := h.Service.MessagesByID(bob, []uuid.UUID{second.ID, secret.ID, missing, first.ID, second.ID})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range views {
		got = append(got, v.Markdown)
	}
	if !slices.Equal(got, []string{"second", "first"}) || !slices.Equal(unavailable, []uuid.UUID{secret.ID, missing}) {
		t.Errorf("read %v, unavailable %v; want second and first, then the secret and the missing one", got, unavailable)
	}

	for _, n := range []int{0, chat.MaxMessagesByID + 1} {
		if _, _, err := h.Service.MessagesByID(bob, make([]uuid.UUID, n)); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%d ids: %v, want invalid input", n, err)
		}
	}
	if _, _, err := h.Service.MessagesByID(bob, make([]uuid.UUID, chat.MaxMessagesByID)); err != nil {
		t.Errorf("%d ids: %v", chat.MaxMessagesByID, err)
	}

	_, unavailable, err = h.Service.MessagesByID(chattest.LimitedKey(ada, general.ID), []uuid.UUID{first.ID, second.ID, secret.ID})
	if err != nil || !slices.Equal(unavailable, []uuid.UUID{second.ID, secret.ID}) {
		t.Errorf("a key limited to #general: unavailable %v, %v", unavailable, err)
	}
}
