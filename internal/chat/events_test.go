// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestEveryChangeTellsWhoMustRefetch(t *testing.T) {
	h := chattest.NewStack(t)
	marks := reactions.New(h.Service, h.Store)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	topic := chat.ChannelTopic(c.ID)
	statistics := "statistics.changed " + identity.AdminsTopic
	want := func(step string, expected ...string) {
		t.Helper()
		if got := chattest.Topics(h.Store.Events()); !slices.Equal(got, expected) {
			t.Errorf("%s:\n got %v\nwant %v", step, got, expected)
		}
	}
	want("create", "channels.changed "+chat.UserTopic(adaID), "channels.changed "+chat.PublicChannels)

	h.Channels.Join(bob, c.ID) //nolint:errcheck // the events show it
	want("join", "member.added "+topic, "channels.changed "+chat.UserTopic(bobID))

	m := h.Post(bob, c.ID, "hi")
	want("post", "message.posted "+topic, statistics)
	h.Messages.Edit(bob, m.ID, new("hello")) //nolint:errcheck // the events show it
	want("edit", "message.edited "+topic)
	marks.React(bob, m.ID, "👍") //nolint:errcheck // the events show it
	marks.React(bob, m.ID, "👍") //nolint:errcheck // the events show it
	want("react twice", "reaction.added "+topic)
	marks.Unreact(bob, m.ID, "👍") //nolint:errcheck // the events show it
	marks.Unreact(bob, m.ID, "👍") //nolint:errcheck // the events show it
	want("unreact twice", "reaction.removed "+topic)
	h.Messages.Delete(bob, m.ID) //nolint:errcheck // the events show it
	want("delete", "message.deleted "+topic, statistics)

	name := "all"
	h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Name: &name}) //nolint:errcheck // the events show it
	want("rename", "channel.updated "+topic, "channels.changed "+chat.PublicChannels)

	h.Channels.RemoveMember(bob, c.ID, bobID) //nolint:errcheck // the events show it
	want("leave", "member.removed "+topic, "channels.changed "+chat.UserTopic(bobID))

	if _, err := h.Messages.Post(bob, c.ID, chat.NewMessage{Markdown: "not a member"}); err == nil {
		t.Fatal("posted without membership")
	}
	want("refused post")
}

func TestARenamedPrivateChannelTellsEachMember(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	c := h.Channel(ada, "team", chat.KindPrivate)
	h.Channels.AddMember(ada, c.ID, bobID) //nolint:errcheck // checked by the events
	h.Store.Events()
	topic := "Plan B"
	h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Topic: &topic}) //nolint:errcheck // the events show it
	got := chattest.Topics(h.Store.Events())
	want := []string{"channel.updated " + chat.ChannelTopic(c.ID), "channels.changed " + chat.UserTopic(adaID), "channels.changed " + chat.UserTopic(bobID)}
	slices.Sort(got[1:])
	slices.Sort(want[1:])
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAnEventCarriesIdentifiersOnly(t *testing.T) {
	channel, message := uuid.MustParse("0193a5d0-0000-7000-8000-000000000001"), uuid.MustParse("0193a5d0-0000-7000-8000-000000000002")
	payload, err := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(channel), ChannelID: channel, MessageID: message}.Payload()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"channelId":"0193a5d0-0000-7000-8000-000000000001","messageId":"0193a5d0-0000-7000-8000-000000000002","type":"message.posted"}`
	if string(payload) != want {
		t.Errorf("payload %s", payload)
	}
}

func TestAReplyNamesItsThreadAndReadingTellsTheReader(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	h.Store.Events()
	h.Reply(ada, root, "reply", false)
	events := h.Store.Events()
	if len(events) != 2 || events[0].Type != chat.MessagePosted || events[0].ThreadRootID != root.ID {
		t.Fatalf("reply events: %+v", events)
	}
	payload, _ := events[0].Payload()
	if !strings.Contains(string(payload), `"threadRootId":"`+root.ID.String()+`"`) {
		t.Errorf("payload %s", payload)
	}
	h.Reading.MarkRead(ada, c.ID, root.ID) //nolint:errcheck // the events show it
	if got := chattest.Topics(h.Store.Events()); !slices.Equal(got, []string{"channel.read " + chat.UserTopic(adaID)}) {
		t.Errorf("read events: %v", got)
	}
}

func TestAChangeOfAConversationTakesItsNextPosition(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	h.Reply(ada, root, "stays in its thread", false)
	h.Post(ada, c.ID, "<@channel> all hands")
	h.Messages.Edit(ada, root.ID, new("root!")) //nolint:errcheck // the events show it
	h.Reading.MarkRead(ada, c.ID, root.ID)      //nolint:errcheck // the events show it

	type told struct {
		kind            chat.EventType
		news, broadcast bool
	}
	var got []told
	var last int64
	for _, e := range h.Store.Events() {
		if !e.Positioned() {
			// A person's own topic carries no position of the conversation.
			if e.Seq != 0 {
				t.Errorf("%s on %s has position %d", e.Type, e.Topic, e.Seq)
			}
			continue
		}
		if e.Seq != last+1 {
			t.Errorf("%s took position %d after %d", e.Type, e.Seq, last)
		}
		last = e.Seq
		if e.Type != chat.MemberAdded {
			got = append(got, told{e.Type, e.News, e.Broadcast})
		}
	}
	// Only a message shown in the channel can be unread there, and only
	// the one that names the channel moves the broadcast.
	want := []told{
		{chat.MessagePosted, true, false}, {chat.MessagePosted, false, false},
		{chat.MessagePosted, true, true}, {chat.MessageEdited, false, false},
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes %+v, want %+v", got, want)
	}
	if page, err := h.History.Messages(ada, c.ID, uuid.UUID{}, 0); err != nil || page.Items[len(page.Items)-1].Seq == 0 {
		t.Errorf("the first message kept no position: %+v, %v", page.Items, err)
	}
	payload, err := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(c.ID), ChannelID: c.ID, Seq: 7}.Payload()
	if err != nil || !strings.Contains(string(payload), `"seq":7`) {
		t.Errorf("payload %s, %v", payload, err)
	}
}

func TestChangesAfterResetsAtAnyGap(t *testing.T) {
	at := func(seqs ...int64) []chat.Change {
		out := make([]chat.Change, len(seqs))
		for i, s := range seqs {
			out[i] = chat.Change{Seq: s, Kind: chat.MessagePosted}
		}
		return out
	}
	for name, c := range map[string]struct {
		since, head int64
		items       []chat.Change
		reset       bool
		n           int
	}{
		"the next ones":            {48, 51, at(49, 50, 51), false, 3},
		"a page of them":           {48, 60, at(49, 50), false, 2},
		"at the head":              {51, 51, nil, false, 0},
		"past the head":            {52, 51, nil, true, 0},
		"the first one pruned":     {48, 51, at(50, 51), true, 0},
		"a hole in the middle":     {48, 51, at(49, 51), true, 0},
		"a hole before the last":   {40, 51, at(41, 42, 43, 45), true, 0},
		"everything after pruned":  {48, 51, nil, true, 0},
		"a conversation unchanged": {0, 0, nil, false, 0},
	} {
		got := chat.ChangesAfter(c.since, c.head, c.items)
		if got.Reset != c.reset || len(got.Items) != c.n || got.Seq != c.head {
			t.Errorf("%s: reset %v with %d changes at %d, want reset %v with %d at %d", name, got.Reset, len(got.Items), got.Seq, c.reset, c.n, c.head)
		}
	}
}

// What a list shows of a conversation changes with a deleted message too,
// and a reply is news in its thread, as an answer that closes there is.
func TestChangesSayWhatTheyMeanBeyondTheConversation(t *testing.T) {
	root := chat.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	reply := chat.Message{ID: uuid.NewV7(), ChannelID: root.ChannelID, ThreadRootID: root.ID}
	both := reply
	both.AlsoInChannel = true
	open := reply
	open.Answer.State = chat.AnswerWriting
	type marks struct{ news, meta, thread bool }
	for name, c := range map[string]struct {
		event chat.Event
		want  marks
	}{
		"a message":               {chat.MessageEvent(chat.MessagePosted, root), marks{news: true}},
		"a reply in its thread":   {chat.MessageEvent(chat.MessagePosted, reply), marks{thread: true}},
		"a reply shown in both":   {chat.MessageEvent(chat.MessagePosted, both), marks{news: true, thread: true}},
		"an answer still open":    {chat.MessageEvent(chat.MessagePosted, open), marks{}},
		"that answer, closed":     {chat.AnswerClosedEvent(open), marks{thread: true}},
		"an answer's next words":  {chat.MessageEvent(chat.AnswerUpdated, open), marks{}},
		"an edit":                 {chat.MessageEvent(chat.MessageEdited, root), marks{}},
		"a deleted message":       {chat.MessageEvent(chat.MessageDeleted, root), marks{meta: true}},
		"a deleted thread reply":  {chat.MessageEvent(chat.MessageDeleted, reply), marks{}},
		"a reaction to a message": {chat.MessageEvent(chat.ReactionAdded, root), marks{}},
	} {
		got := marks{c.event.News, c.event.Meta, c.event.ThreadNews}
		if got != c.want || c.event.ListChanged() != (c.want.news || c.want.meta) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
