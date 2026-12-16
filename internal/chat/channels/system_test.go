// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

// Joining, leaving, adding, removing, renaming, a new topic and
// description and archiving each leave a line in the channel, by whoever
// made the change, oldest first here.
func TestChannelChangesLeaveSystemMessages(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, carolID := h.Member()
	c := h.Channel(ada, "plans", chat.KindPublic)
	mustDo(t, func() error { _, err := h.Channels.Join(bob, c.ID); return err })
	mustDo(t, func() error { _, err := h.Channels.AddMember(ada, c.ID, carolID); return err })
	mustDo(t, func() error { return h.Channels.RemoveMember(ada, c.ID, carolID) })
	mustDo(t, func() error { return h.Channels.RemoveMember(bob, c.ID, bobID) })
	mustDo(t, func() error {
		_, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Name: new("roadmap"), Topic: new("Q1"), Description: new("What comes")})
		return err
	})
	mustDo(t, func() error {
		_, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Archived: new(true)})
		return err
	})
	mustDo(t, func() error {
		_, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Archived: new(false)})
		return err
	})

	want := []struct {
		by uuid.UUID
		s  chat.System
	}{
		{bobID, chat.System{Kind: chat.SystemJoined}},
		{adaID, chat.System{Kind: chat.SystemAdded, UserID: carolID}},
		{adaID, chat.System{Kind: chat.SystemRemoved, UserID: carolID}},
		{bobID, chat.System{Kind: chat.SystemLeft}},
		{adaID, chat.System{Kind: chat.SystemRenamed, From: "plans", To: "roadmap"}},
		{adaID, chat.System{Kind: chat.SystemTopic, To: "Q1"}},
		{adaID, chat.System{Kind: chat.SystemDescription, To: "What comes"}},
		{adaID, chat.System{Kind: chat.SystemArchived}},
		{adaID, chat.System{Kind: chat.SystemUnarchived}},
	}
	got := systemLines(t, h, ada, c.ID)
	if len(got) != len(want) {
		t.Fatalf("lines %+v", got)
	}
	for i, w := range want {
		if got[i].AuthorID != w.by || *got[i].System != w.s {
			t.Errorf("line %d: %v %+v, want %v %+v", i, got[i].AuthorID, *got[i].System, w.by, w.s)
		}
	}
}

// A channel's grant for an agent that is no member leaves a line by its
// owner naming the agent and the grant, and channel.updated so its
// readers refetch.
func TestAnAgentsGrantLeavesALine(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "plans", chat.KindPublic)
	agent := uuid.NewV7()
	mustDo(t, func() error { return h.Service.PostAgentGrant(ada, c.ID, agent, "thread") })
	got := systemLines(t, h, ada, c.ID)
	want := chat.System{Kind: chat.SystemAgentGrant, UserID: agent, To: "thread"}
	if len(got) != 1 || got[0].AuthorID != adaID || *got[0].System != want {
		t.Fatalf("lines %+v", got)
	}
	events := h.Store.Events()
	last := events[len(events)-1]
	if last.Type != chat.ChannelUpdated || last.ChannelID != c.ID {
		t.Errorf("the last event %+v, want channel.updated", last)
	}
}

// A line is no message to read, reply to, react to, edit, delete or pin,
// even for the channel's owner, and a
// direct conversation has none.
func TestASystemMessageIsNoMessageToAnswer(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "plans", chat.KindPublic)
	mustDo(t, func() error { _, err := h.Channels.Join(bob, c.ID); return err })
	line := systemLines(t, h, ada, c.ID)[0]
	if mine, err := h.Channels.MyChannels(ada, uuid.UUID{}, 10, nil); err != nil || mine.Items[0].Unread || !mine.Items[0].LastActivityAt.Equal(c.CreatedAt) {
		t.Errorf("unread and activity of a line: %+v, %v", mine.Items, err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "hi", ThreadRootID: line.ID}); !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("reply: %v", err)
	}
	if err := reactions.New(h.Service, h.Store).React(ada, line.ID, "👍"); !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("reaction: %v", err)
	}
	if _, err := h.Messages.Edit(bob, line.ID, new("edited")); !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("edit: %v", err)
	}
	for _, who := range []context.Context{ada, bob} {
		if err := h.Messages.Delete(who, line.ID); !errors.Is(err, chat.ErrSystemMessage) {
			t.Errorf("delete: %v", err)
		}
	}
	if err := organizing.New(h.Service, h.Store).Pin(ada, line.ID); !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("pin: %v", err)
	}
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if lines := systemLines(t, h, ada, direct.ID); len(lines) != 0 {
		t.Errorf("a direct conversation has lines %+v", lines)
	}
}

// systemLines are the system messages of a channel, oldest first.
func systemLines(t *testing.T, h *chattest.Stack, as context.Context, channelID uuid.UUID) []chat.MessageView {
	t.Helper()
	page, err := h.History.Messages(as, channelID, uuid.UUID{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []chat.MessageView
	for _, m := range slices.Backward(page.Items) {
		if m.System != nil {
			out = append(out, m)
		}
	}
	return out
}

func mustDo(t *testing.T, do func() error) {
	t.Helper()
	if err := do(); err != nil {
		t.Fatal(err)
	}
}
