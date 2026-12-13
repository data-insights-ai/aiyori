// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

// mine is the caller's view of the conversation in their own list.
func mine(t *testing.T, h *chattest.Stack, ctx context.Context, id uuid.UUID) chat.ChannelView {
	t.Helper()
	page, err := h.Channels.MyChannels(ctx, uuid.UUID{}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range page.Items {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("%s is not in the list", id)
	return chat.ChannelView{}
}

func TestADirectConversationWithADeactivatedPersonIsReadOnly(t *testing.T) {
	for _, gone := range []string{"disabled", "erased"} {
		t.Run(gone, func(t *testing.T) { readOnlyOnceGone(t, gone) })
	}
}

// readOnlyOnceGone checks a direct conversation whose other member is
// gone (disabled or erased): it takes nothing new and stays readable.
func readOnlyOnceGone(t *testing.T, gone string) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	said := h.Post(ada, dm.ID, "hello")
	h.Post(bob, dm.ID, "hi")
	if gone == "disabled" {
		h.Accounts[bobID] = false
	} else {
		delete(h.Accounts, bobID)
	}
	_, err = h.Messages.Post(ada, dm.ID, chat.NewMessage{Markdown: "still there?"})
	if !errors.Is(err, chat.ErrDeactivated) || !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("a post: %v", err)
	}
	if _, err := h.Messages.Post(ada, dm.ID, chat.NewMessage{Markdown: "in the thread", ThreadRootID: said.ID}); !errors.Is(err, chat.ErrDeactivated) {
		t.Fatalf("a reply: %v", err)
	}
	if err := h.Messages.CanPost(ada, dm.ID, chat.NewMessage{Markdown: "later"}); !errors.Is(err, chat.ErrDeactivated) {
		t.Fatalf("CanPost, which scheduled messages and drafts ask: %v", err)
	}
	if err := reactions.New(h.Service, h.Store).React(ada, said.ID, "👍"); !errors.Is(err, chat.ErrDeactivated) {
		t.Fatalf("a reaction: %v", err)
	}
	if err := organizing.New(h.Service, h.Store).Pin(ada, said.ID); !errors.Is(err, chat.ErrDeactivated) {
		t.Fatalf("a pin: %v", err)
	}
	if _, err := h.Messages.Edit(ada, said.ID, new("hello again")); err != nil {
		t.Fatalf("editing one's own message stays open: %v", err)
	}
	if v := mine(t, h, ada, dm.ID); !v.Deactivated {
		t.Errorf("the list does not mark it: %+v", v)
	}
	if v, err := h.Service.Channel(ada, dm.ID); err != nil || !v.Deactivated {
		t.Errorf("getChannel: %+v, %v", v, err)
	}
	if page, err := h.History.Messages(ada, dm.ID, uuid.UUID{}, 10); err != nil || len(page.Items) != 2 {
		t.Errorf("it stays readable: %+v, %v", page.Items, err)
	}
}

func TestADirectConversationOpensAgainWithTheAccount(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	h.Accounts[bobID] = false
	if _, err := h.Messages.Post(ada, dm.ID, chat.NewMessage{Markdown: "hello"}); !errors.Is(err, chat.ErrDeactivated) {
		t.Fatalf("while disabled: %v", err)
	}
	h.Accounts[bobID] = true
	h.Post(ada, dm.ID, "welcome back")
	if v := mine(t, h, ada, dm.ID); v.Deactivated {
		t.Errorf("still marked: %+v", v)
	}
}

func TestAGroupConversationStaysOpenWhileAnotherIsActive(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	_, carlaID := h.Member()
	group, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID, carlaID})
	if err != nil {
		t.Fatal(err)
	}
	h.Accounts[bobID] = false
	h.Post(ada, group.ID, "carla is still here")
	if v := mine(t, h, ada, group.ID); v.Deactivated {
		t.Errorf("marked with carla active: %+v", v)
	}
	h.Accounts[carlaID] = false
	if _, err := h.Messages.Post(ada, group.ID, chat.NewMessage{Markdown: "anyone?"}); !errors.Is(err, chat.ErrDeactivated) {
		t.Errorf("with everyone else gone: %v", err)
	}
}
