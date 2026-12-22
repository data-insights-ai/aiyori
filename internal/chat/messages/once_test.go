// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
)

// onceKey is a request's Idempotency-Key: what it posted, and what the
// store says to the next one.
type onceKey struct {
	posted uuid.UUID
	fail   error
}

func (k *onceKey) Key() string { return "key" }

func (k *onceKey) Posted() uuid.UUID { return k.posted }

func (k *onceKey) Note(_ context.Context, id uuid.UUID) error {
	if k.fail == nil {
		k.posted = id
	}
	return k.fail
}

// A key that posted a message gets it again, whole, although its answer
// was lost; a quote's too, once what it quotes is gone. A key another
// request used meanwhile posts nothing.
func TestAKeyPostsOneMessage(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	original := h.Post(ada, c.ID, "the plan")
	post, quote := &onceKey{}, &onceKey{}
	in := chat.NewMessage{Markdown: "deployed", Once: post}
	asked := messages.QuoteRequest{ChannelID: c.ID, Markdown: "look", Once: quote}
	first, err := h.Messages.Post(ada, c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := h.Messages.Quote(ada, original.ID, asked)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(ada, original.ID); err != nil {
		t.Fatal(err)
	}
	if again, err := h.Messages.Post(ada, c.ID, in); err != nil || again.ID != first.ID || again.Markdown != "deployed" {
		t.Errorf("posted again: %+v, %v", again, err)
	}
	if again, err := h.Messages.Quote(ada, original.ID, asked); err != nil || again.ID != quoted.ID || again.Markdown != quoted.Markdown {
		t.Errorf("quoted again: %+v, %v", again, err)
	}
	overtaken := &onceKey{fail: chat.ErrConflict}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "deployed", Once: overtaken}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("overtaken by its retry: %v, want ErrConflict", err)
	}
	page, err := h.History.Messages(ada, c.ID, uuid.UUID{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(chattest.Texts(page.Items)); got != 3 { // the post, the quote and the deleted original
		t.Errorf("%d messages, want 3", got)
	}
}

// Someone taken out of the channel who posts again with the id or the key
// of their old message learns that it is posted, not what others did with
// it since.
func TestAMessagePostedBeforeItsAuthorLeftShowsNothingNew(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "room", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	key := &onceKey{}
	own, err := h.Messages.Post(bob, c.ID, chat.NewMessage{ID: uuid.NewV7(), Markdown: "mine", Once: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "a reply", ThreadRootID: own.ID}); err != nil {
		t.Fatal(err)
	}
	byID, byKey := chat.NewMessage{ID: own.ID, Markdown: "mine"}, chat.NewMessage{Markdown: "mine", Once: key}
	for name, in := range map[string]chat.NewMessage{"id": byID, "key": byKey} {
		again, err := h.Messages.Post(bob, c.ID, in)
		if err != nil || again.Thread.Replies != 1 {
			t.Errorf("a member again with its %s: %+v, %v, want the message with its reply", name, again, err)
		}
	}
	if err := h.Channels.RemoveMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]chat.NewMessage{"id": byID, "key": byKey} {
		again, err := h.Messages.Post(bob, c.ID, in)
		if err != nil || again.ID != own.ID || again.Thread.Replies != 0 {
			t.Errorf("taken out, again with its %s: %+v, %v, want the bare message", name, again, err)
		}
	}
}
