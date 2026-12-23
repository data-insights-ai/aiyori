// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// asking is a private channel of ada in which a message asked an agent
// that is no member: five messages with a thread of five replies before
// it, and as many after.
type asking struct {
	h              *chattest.Stack
	channel        uuid.UUID
	asked          chat.MessageView
	root           chat.MessageView
	later, laterIn uuid.UUID
}

func newAsking(t *testing.T) asking {
	h := newHarness(t)
	ada, _ := h.Member()
	a := asking{h: h, channel: h.Channel(ada, "plans", chat.KindPrivate).ID}
	a.root = h.Post(ada, a.channel, "root")
	for i := range 5 {
		h.Post(ada, a.channel, "old "+strconv.Itoa(i))
		h.Reply(ada, a.root, "old reply "+strconv.Itoa(i), false)
	}
	a.asked = h.Post(ada, a.channel, "asked")
	for i := range 5 {
		a.later = h.Post(ada, a.channel, "new "+strconv.Itoa(i)).ID
		a.laterIn = h.Reply(ada, a.root, "new reply "+strconv.Itoa(i), false).ID
	}
	return a
}

// agent is the agent asked, whose invocation reads the reach.
func (a asking) agent(reach chat.Reach, thread uuid.UUID) context.Context {
	id := uuid.NewV7()
	a.h.Accounts[id] = true
	a.h.Invocations.Opened(chat.Invocation{
		ID: uuid.NewV7(), AgentID: id, ChannelID: a.channel, MessageID: a.asked.ID, ThreadRootID: thread, ReplyID: uuid.NewV7(),
		Grant: chat.Grant{Reach: reach},
	})
	return identity.WithPrincipal(a.h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()})
}

// An agent that is no member gets full pages of what its grant reads,
// however much was posted after the message that asked it, and a cursor
// as long as more follows: a channel's list.
func TestAGrantPagesAChannelToItsOldestMessage(t *testing.T) {
	a := newAsking(t)
	agent := a.agent(chat.ReachConversation, uuid.UUID{})
	var got []string
	var before uuid.UUID
	for {
		page, err := a.h.History.Messages(agent, a.channel, before, 3)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, chattest.Texts(page.Items)...)
		if before = page.Next; before == (uuid.UUID{}) {
			break
		}
		if len(page.Items) != 3 {
			t.Fatalf("a page of %v with more to follow, want 3", chattest.Texts(page.Items))
		}
	}
	if want := []string{"asked", "old 4", "old 3", "old 2", "old 1", "old 0", "root"}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// The same for a thread's replies.
func TestAGrantPagesAThreadToItsOldestReply(t *testing.T) {
	a := newAsking(t)
	agent := a.agent(chat.ReachThread, a.root.ID)
	page, err := a.h.History.Replies(agent, a.root.ID, uuid.UUID{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(chattest.Texts(page.Items), []string{"old reply 4", "old reply 3", "old reply 2"}) || page.Next == (uuid.UUID{}) {
		t.Fatalf("the newest page: %v, next %v", chattest.Texts(page.Items), page.Next)
	}
	page, err = a.h.History.Replies(agent, a.root.ID, page.Next, 3)
	if err != nil || !slices.Equal(chattest.Texts(page.Items), []string{"old reply 1", "old reply 0"}) || page.Next != (uuid.UUID{}) {
		t.Errorf("the oldest page: %v, next %v, %v", chattest.Texts(page.Items), page.Next, err)
	}
}

// Around the message that asked, the older messages fill the page, and
// nothing newer is said to follow.
func TestAGrantsPageAroundTheAskingMessageIsFull(t *testing.T) {
	a := newAsking(t)
	agent := a.agent(chat.ReachConversation, uuid.UUID{})
	page, err := a.h.History.MessagesAround(agent, a.channel, a.asked.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(chattest.Texts(page.Items), []string{"asked", "old 4", "old 3", "old 2", "old 1"}) ||
		page.Next == (uuid.UUID{}) || page.Prev != (uuid.UUID{}) {
		t.Errorf("around: %v, next %v, prev %v", chattest.Texts(page.Items), page.Next, page.Prev)
	}
	page, err = a.h.History.MessagesAfter(agent, a.channel, page.Next, 5)
	if err != nil || !slices.Equal(chattest.Texts(page.Items), []string{"asked", "old 4", "old 3", "old 2"}) || page.Prev != (uuid.UUID{}) {
		t.Errorf("after: %v, prev %v, %v", chattest.Texts(page.Items), page.Prev, err)
	}
}

// A message its grant does not read is no place to page around, in a
// channel or in a thread.
func TestAGrantPagesAroundNothingItDoesNotRead(t *testing.T) {
	a := newAsking(t)
	agent := a.agent(chat.ReachConversation, uuid.UUID{})
	if _, err := a.h.History.MessagesAround(agent, a.channel, a.later, 5); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("around a later message: %v", err)
	}
	if _, err := a.h.History.RepliesAround(agent, a.root.ID, a.laterIn, 5); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("around a later reply: %v", err)
	}
}
