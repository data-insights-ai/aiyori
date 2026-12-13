// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notices_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// requests returns the notify requests the committed transactions wrote.
func requests(t *testing.T, h *chattest.Stack) []notify.Request {
	t.Helper()
	var out []notify.Request
	for _, m := range h.Store.Notices() {
		if r, ok := m.(notify.Request); ok {
			out = append(out, r)
		}
	}
	return out
}

func recipientsOf(r notify.Request) []string {
	var out []string
	for _, rc := range r.Recipients {
		out = append(out, rc.UserID.String()+" "+string(rc.Source))
	}
	slices.Sort(out)
	return out
}

func TestAPostAsksNotifyWhoToTell(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	cyd, cydID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.Join(cyd, general.ID); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()

	root := h.Post(ada, general.ID, "plan")
	r := requests(t, h)
	if len(r) != 1 || len(r[0].Recipients) != 0 || !r[0].Keywords || r[0].ActorID != adaID || r[0].MessageID != root.ID {
		t.Fatalf("channel message: %+v, want keywords only", r)
	}
	h.Reply(bob, root, "yes", false)
	h.Store.Notices()
	h.Reply(cyd, root, "me too", false)
	r = requests(t, h)
	want := []string{adaID.String() + " threadReply", bobID.String() + " threadReply", cydID.String() + " threadReply"}
	slices.Sort(want)
	if len(r) != 1 || !slices.Equal(recipientsOf(r[0]), want) || r[0].ThreadRootID != root.ID {
		t.Errorf("reply: %v, want everyone in the thread (notify drops the actor)", recipientsOf(r[0]))
	}

	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	h.Post(ada, direct.ID, "hi")
	if r = requests(t, h); len(r) != 1 || !slices.Contains(recipientsOf(r[0]), bobID.String()+" direct") {
		t.Errorf("direct: %+v, want bob as direct", r)
	}
}

func TestReadingAChannelTellsNotifyWhatWasSeen(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, c.ID, "news")
	h.Store.Notices()
	if err := h.Reading.MarkRead(bob, c.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	got := h.Store.Notices()
	if len(got) != 1 || got[0] != (notify.Seen{UserID: bobID, ChannelID: c.ID, UpTo: m.ID, At: h.Now}) {
		t.Errorf("notices = %+v, want bob's seen", got)
	}
}

func TestAReplyLeavesOutWhoWasRemovedFromAPrivateChannel(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "design", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	root := h.Post(ada, c.ID, "plan")
	h.Reply(bob, root, "my part", false)
	if err := h.Channels.RemoveMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	h.Reply(ada, root, "thanks", false)
	r := requests(t, h)
	if len(r) != 1 || !slices.Equal(recipientsOf(r[0]), []string{adaID.String() + " threadReply"}) {
		t.Errorf("recipients = %v, want only ada (notify drops the actor)", recipientsOf(r[0]))
	}
}

// A post tells each person it mentions in a request of their own, under
// an id of the message and the person, and leaves them out of the rest; an
// edit asks for those it mentions newly under the same id, so removing
// someone and adding them back asks for the same notification. <@channel>
// asks for none.
func TestMentionsAskNotifyOnPostAndEdit(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, cydID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	m := h.Post(ada, general.ID, "<@"+bobID.String()+"> look <@channel>")
	r := requests(t, h)
	if len(r) != 2 || r[0].ID != notify.DerivedID(m.ID, "mention", bobID) || !slices.Equal(recipientsOf(r[0]), []string{bobID.String() + " mention"}) {
		t.Fatalf("post: %+v, want bob's mention first", r)
	}
	if len(r[1].Recipients) != 0 || !r[1].Keywords || !slices.Equal(r[1].Skip, []uuid.UUID{bobID}) {
		t.Fatalf("post: %+v, want the keyword request skipping bob", r[1])
	}
	edit := func(text string) []notify.Request {
		t.Helper()
		if _, err := h.Messages.Edit(ada, m.ID, &text); err != nil {
			t.Fatal(err)
		}
		return requests(t, h)
	}
	if r := edit("<@" + bobID.String() + "> and <@" + cydID.String() + ">"); len(r) != 1 ||
		r[0].ID != notify.DerivedID(m.ID, "mention", cydID) || !slices.Equal(recipientsOf(r[0]), []string{cydID.String() + " mention"}) {
		t.Fatalf("edit adding cyd: %+v", r)
	}
	if r := edit("nobody"); len(r) != 0 {
		t.Fatalf("edit removing mentions asked for %+v", r)
	}
	if r := edit("<@" + bobID.String() + "> again"); len(r) != 1 || r[0].ID != notify.DerivedID(m.ID, "mention", bobID) {
		t.Fatalf("mentioning bob again: %+v, want the post's request id", r)
	}
}

// Deleting a message and removing someone tell notify which notifications
// lead nowhere any more.
func TestDeleteAndRemovalTellNotifyWhatIsGone(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	c := h.Channel(ada, "design", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, c.ID, "draft")
	h.Store.Notices()
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Channels.RemoveMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	var gone []notify.Gone
	for _, n := range h.Store.Notices() {
		if g, ok := n.(notify.Gone); ok {
			gone = append(gone, g)
		}
	}
	want := []notify.Gone{{MessageID: m.ID, ChannelID: c.ID}, {UserID: bobID, ChannelID: c.ID}}
	if !slices.Equal(gone, want) {
		t.Errorf("gone = %+v, want %+v", gone, want)
	}
}

// Every request about a message carries its priority, the mention's too.
func TestAnUrgentMessagesRequestsCarryItsPriority(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	h.Store.Notices()
	_, err := h.Messages.Post(ada, general.ID, chat.NewMessage{Markdown: "<@" + bobID.String() + "> now", Priority: chat.Priority{Level: chat.PriorityUrgent}})
	if err != nil {
		t.Fatal(err)
	}
	r := requests(t, h)
	if len(r) != 2 || r[0].Priority != notify.PriorityUrgent || r[1].Priority != notify.PriorityUrgent {
		t.Errorf("requests = %+v, want both urgent", r)
	}
}
