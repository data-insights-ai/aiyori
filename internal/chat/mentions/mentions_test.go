// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// mentionsOf is the caller's mention count in their first channel.
func mentionsOf(t *testing.T, h *chattest.Stack, ctx context.Context) int {
	t.Helper()
	page, err := h.Channels.MyChannels(ctx, uuid.UUID{}, 0, nil)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("my channels: %v", err)
	}
	return page.Items[0].Mentions + page.Items[0].Broadcasts
}

func TestAMentionCountsForTheMentionedUntilRead(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the posts below need it
	h.Store.Events()

	root := h.Post(bob, c.ID, "hi "+chattest.Mention(adaID)+" and "+chattest.Mention(adaID)+", "+chattest.Mention(bobID))
	got := chattest.Topics(h.Store.Events())
	want := []string{"message.posted " + chat.ChannelTopic(c.ID), "mention.added " + chat.UserTopic(adaID), "statistics.changed " + identity.AdminsTopic}
	if !slices.Equal(got, want) {
		t.Errorf("events %v: one mention event for ada, none for the author", got)
	}
	// A reply only in its thread is passed by reading the channel, so it
	// does not count; one also in the channel does.
	h.Reply(bob, root, "look "+chattest.Mention(adaID), false)
	h.Reply(bob, root, "and here "+chattest.Mention(adaID), true)
	h.Post(bob, c.ID, "code `"+chattest.Mention(adaID)+"` and\n```\n"+chattest.Mention(adaID)+"\n```")
	if got := mentionsOf(t, h, ada); got != 2 {
		t.Errorf("%d mentions, want the message and the reply also in the channel", got)
	}
	if got := mentionsOf(t, h, bob); got != 0 {
		t.Errorf("the author has %d mentions", got)
	}
	last := h.Post(bob, c.ID, "later")
	if err := h.Reading.MarkRead(ada, c.ID, last.ID); err != nil {
		t.Fatal(err)
	}
	if got := mentionsOf(t, h, ada); got != 0 {
		t.Errorf("after reading: %d mentions", got)
	}
}

func TestAMentionReachesOnlyWhoMayRead(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	_, eveID := h.Member()
	design := h.Channel(ada, "design", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, design.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	unknown := uuid.NewV7()
	h.Post(ada, design.ID, chattest.Mention(eveID)+" "+chattest.Mention(unknown)+" "+chattest.Mention(bobID))
	got := chattest.Topics(h.Store.Events())
	if slices.Contains(got, "mention.added "+chat.UserTopic(eveID)) || slices.Contains(got, "mention.added "+chat.UserTopic(unknown)) {
		t.Errorf("an outsider of a private channel heard of it: %v", got)
	}
	if !slices.Contains(got, "mention.added "+chat.UserTopic(bobID)) {
		t.Errorf("the member was not told: %v", got)
	}

	// In a public channel everyone enabled may read, members or not.
	general := h.Channel(ada, "general", chat.KindPublic)
	h.Store.Events()
	h.Post(ada, general.ID, chattest.Mention(eveID)+" "+chattest.Mention(unknown))
	got = chattest.Topics(h.Store.Events())
	want := []string{
		"message.posted " + chat.ChannelTopic(general.ID), "mention.added " + chat.UserTopic(eveID), "statistics.changed " + identity.AdminsTopic,
	}
	if !slices.Equal(got, want) {
		t.Errorf("public channel events %v", got)
	}
}

func TestAnEditChangesWhoIsMentioned(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	carla, carlaID := h.Member()
	c := h.Channel(bob, "general", chat.KindPublic)
	h.Channels.Join(ada, c.ID)   //nolint:errcheck // the counts below need it
	h.Channels.Join(carla, c.ID) //nolint:errcheck // the counts below need it
	m := h.Post(bob, c.ID, "hi "+chattest.Mention(adaID))
	h.Store.Events()

	if _, err := h.Messages.Edit(bob, m.ID, new("hi "+chattest.Mention(carlaID)+" "+chattest.Mention(adaID))); err != nil {
		t.Fatal(err)
	}
	got := chattest.Topics(h.Store.Events())
	if !slices.Equal(got, []string{"message.edited " + chat.ChannelTopic(c.ID), "mention.added " + chat.UserTopic(carlaID)}) {
		t.Errorf("edit events %v: only the newly mentioned hears", got)
	}
	if _, err := h.Messages.Edit(bob, m.ID, new("hi "+chattest.Mention(carlaID))); err != nil {
		t.Fatal(err)
	}
	if got := mentionsOf(t, h, ada); got != 0 {
		t.Errorf("ada, no longer mentioned, has %d", got)
	}
	if got := mentionsOf(t, h, carla); got != 1 {
		t.Errorf("carla has %d mentions", got)
	}
	if err := h.Messages.Delete(bob, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := mentionsOf(t, h, carla); got != 0 {
		t.Errorf("a deleted message still mentions: %d", got)
	}
}

// A mention, an assistant's too, asks whether the people it names are
// members; it never reads the channel's member list, which would cost a
// channel of thousands its thousands on every such message.
func TestAMentionReadsNoMemberList(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, outsiderID := h.Member()
	for _, kind := range []chat.Kind{chat.KindPublic, chat.KindPrivate} {
		c := h.Channel(ada, "team-"+string(kind), kind)
		if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
			t.Fatal(err)
		}
		before := h.Store.MemberListings()
		text := "hi " + chattest.Mention(adaID) + " " + chattest.Mention(outsiderID)
		h.Post(bob, c.ID, text)
		a, err := h.Service.Kernel().AccessTo(bob, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		set, err := mentions.New(h.Service, h.Store).OfAnswer(bob, a, text)
		if err != nil || !slices.Equal(set.People, []uuid.UUID{adaID}) {
			t.Errorf("%s: an answer mentions %v, %v, want ada alone", kind, set.People, err)
		}
		if got := h.Store.MemberListings() - before; got != 0 {
			t.Errorf("%s: a mention read the member list %d times", kind, got)
		}
	}
}
