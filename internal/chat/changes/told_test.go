// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestTheHeadersSayWhoIsToldOfAChange(t *testing.T) {
	channel, root := uuid.NewV7(), uuid.NewV7()
	head := chat.Advance{Seq: 9, LastMsgSeq: 8, LastBroadcastSeq: 3, LastMetaSeq: 9}
	on := func(e chat.Event) chat.Event {
		e.Topic, e.ChannelID = chat.ChannelTopic(channel), channel
		return e
	}
	inBoth := changes.Told{Members: true, Advance: head, Thread: root}
	for name, c := range map[string]struct {
		event chat.Event
		want  changes.Told
	}{
		"a message in the channel":   {on(chat.Event{Type: chat.MessagePosted, News: true}), changes.Told{Members: true, Advance: head}},
		"a mention of everyone":      {on(chat.Event{Type: chat.MessageEdited, Broadcast: true}), changes.Told{Members: true, Advance: head}},
		"a new name":                 {on(chat.Event{Type: chat.ChannelUpdated, Meta: true}), changes.Told{Members: true, Advance: head}},
		"a reply in its thread":      {on(chat.Event{Type: chat.MessagePosted, ThreadRootID: root, ThreadNews: true}), changes.Told{Thread: root}},
		"a reply shown in both":      {on(chat.Event{Type: chat.MessagePosted, ThreadRootID: root, ThreadNews: true, News: true}), inBoth},
		"a reaction":                 {on(chat.Event{Type: chat.ReactionAdded}), changes.Told{}},
		"thread news without thread": {on(chat.Event{Type: chat.MessagePosted, ThreadNews: true}), changes.Told{}},
	} {
		headers := changes.Headers(c.event, head)
		if (headers == nil) != (c.want == changes.Told{}) {
			t.Errorf("%s: headers %v", name, headers)
		}
		got, err := changes.ParseHeaders(headers)
		if err != nil || got != c.want {
			t.Errorf("%s: told %+v, %v, want %+v", name, got, err, c.want)
		}
	}
	for _, bad := range []map[string]string{{"advance": "1.2.3"}, {"advance": "1.2.3.4"}, {"advance": "1.2.3.4.5"}, {"advance": "1.2.x.4"}, {"thread": "no id"}} {
		if _, err := changes.ParseHeaders(bad); err == nil {
			t.Errorf("headers %v were read", bad)
		}
	}
}

func TestWhoIsToldIsReadWhenTheyAreTold(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	eve, eveID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.Join(eve, c.ID); err != nil {
		t.Fatal(err)
	}
	root := h.Post(ada, c.ID, "root")
	h.Reply(bob, root, "reply", false)
	sorted := func(ids []uuid.UUID) []uuid.UUID {
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return a.Compare(b) })
		return ids
	}
	members, err := h.Changes.Members(ada, c.ID)
	if err != nil || !slices.Equal(sorted(members), sorted([]uuid.UUID{adaID, bobID, eveID})) {
		t.Errorf("members %v, %v", members, err)
	}
	followers, err := h.Changes.Followers(ada, c.ID, root.ID)
	if err != nil || !slices.Equal(sorted(followers), sorted([]uuid.UUID{adaID, bobID})) {
		t.Errorf("followers %v, %v, want who wrote in the thread", followers, err)
	}
	// Who left before the telling is told nothing.
	if err := h.Channels.RemoveMember(bob, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if members, _ := h.Changes.Members(ada, c.ID); slices.Contains(members, bobID) {
		t.Errorf("members %v still name who left", members)
	}
	if followers, _ := h.Changes.Followers(ada, c.ID, root.ID); slices.Contains(followers, bobID) {
		t.Errorf("followers %v still name who left", followers)
	}
	// A thread is its conversation's: asked for under another one, or for
	// a message that is no thread's first, nobody follows it.
	other := h.Channel(ada, "other", chat.KindPublic)
	reply := h.Reply(ada, root, "another", false)
	for name, got := range map[string]func() ([]uuid.UUID, error){
		"another conversation": func() ([]uuid.UUID, error) { return h.Changes.Followers(ada, other.ID, root.ID) },
		"a reply":              func() ([]uuid.UUID, error) { return h.Changes.Followers(ada, c.ID, reply.ID) },
		"no message":           func() ([]uuid.UUID, error) { return h.Changes.Followers(ada, c.ID, uuid.NewV7()) },
	} {
		if ids, err := got(); err != nil || len(ids) != 0 {
			t.Errorf("%s: followers %v, %v, want none", name, ids, err)
		}
	}
}

func TestOnlyChatsOwnHeadersSayWhoIsTold(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"none":                {"", ""},
		"another header":      {`{"trace":"abc"}`, `{"trace":"abc"}`},
		"a forged advance":    {`{"advance":"1.1.0.0"}`, ""},
		"a forged thread":     {`{"thread":"0193a5d0-0000-7000-8000-000000000001","trace":"abc"}`, `{"trace":"abc"}`},
		"both, and one other": {`{"advance":"1.1.0.0","thread":"x","trace":"abc"}`, `{"trace":"abc"}`},
	} {
		got, err := changes.WithoutTold([]byte(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %s, %v, want %s", name, got, err, c.want)
		}
	}
	if _, err := changes.WithoutTold([]byte(`not json`)); err == nil {
		t.Error("headers that are no JSON passed")
	}
}

func TestTheHeadersSayWhetherTheConversationIsLarge(t *testing.T) {
	channel := uuid.NewV7()
	posted := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(channel), ChannelID: channel, News: true}
	since := time.Unix(1_796_000_000, 0)
	for _, head := range []chat.Advance{
		{Seq: 4, LastMsgSeq: 4},
		{Seq: 4, LastMsgSeq: 4, Large: true, LargeSince: since},
		{Seq: 4, LastMsgSeq: 4, LargeSince: since}, // small again
	} {
		got, err := changes.ParseHeaders(changes.Headers(posted, head))
		if err != nil || got.Advance.Large != head.Large || !got.Advance.LargeSince.Equal(head.LargeSince) || got.Advance.Seq != 4 {
			t.Errorf("%+v came back as %+v, %v", head, got.Advance, err)
		}
	}
	// How it stands is sent without its size.
	if payload := string(changes.AdvancedPayload(channel, chat.Advance{Seq: 4, Large: true, LargeSince: since})); strings.Contains(payload, "arge") {
		t.Errorf("the payload %s says the size", payload)
	}
}

// Whom a proposal is told in person: a small conversation's members,
// nobody of a large one, whose every open browser would refetch at once.
func TestOnlyASmallConversationsMembersAreToldInPerson(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	members, err := h.Changes.MembersIfSmall(ada, c.ID)
	if err != nil || !slices.Equal(members, []uuid.UUID{adaID}) {
		t.Fatalf("members %v, %v, want ada", members, err)
	}
	for range chat.LargeFrom {
		eve, _ := h.Member()
		if _, err := h.Channels.Join(eve, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	members, err = h.Changes.MembersIfSmall(ada, c.ID)
	if err != nil || len(members) != 0 {
		t.Errorf("%d members of a large conversation, %v, want none", len(members), err)
	}
}
