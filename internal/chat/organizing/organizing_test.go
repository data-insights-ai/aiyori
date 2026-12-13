// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package organizing_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
)

func TestMembersPinAndEveryReaderSeesThePins(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	first, second := h.Post(ada, c.ID, "first"), h.Post(ada, c.ID, "second")
	h.Store.Events()

	if err := h.service.Pin(bob, first.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a reader who is no member pinned: %v", err)
	}
	for _, id := range []uuid.UUID{first.ID, second.ID, second.ID} {
		h.Now = h.Now.Add(time.Second)
		if err := h.service.Pin(ada, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := chattest.Topics(h.Store.Events()); len(got) != 2 || got[0] != "message.pinned "+chat.ChannelTopic(c.ID) {
		t.Errorf("events %v, want one per new pin", got)
	}
	pins, err := h.service.Pins(bob, c.ID)
	if err != nil || len(pins) != 2 || pins[0].Message.Markdown != "second" || pins[1].PinnedBy != adaID {
		t.Fatalf("pins = %+v, %v", pins, err)
	}

	if err := h.service.Unpin(ada, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(ada, first.ID); err != nil {
		t.Fatal(err)
	}
	if pins, _ := h.service.Pins(bob, c.ID); len(pins) != 0 {
		t.Errorf("unpinned or deleted messages are still pinned: %+v", pins)
	}
	if err := h.service.Pin(ada, first.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("pinned a deleted message: %v", err)
	}
}

func TestAChannelHasAtMostMaxPinsAndADeletedMessageFreesItsPin(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	var first uuid.UUID
	for i := range organizing.MaxPins {
		m := h.Post(ada, c.ID, "x")
		if i == 0 {
			first = m.ID
		}
		if err := h.service.Pin(ada, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	more := h.Post(ada, c.ID, "one more").ID
	if err := h.service.Pin(ada, more); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("pin %d: %v, want chat.ErrConflict", organizing.MaxPins+1, err)
	}
	h.Store.Events()
	if err := h.Messages.Delete(ada, first); err != nil {
		t.Fatal(err)
	}
	if got := chattest.Topics(h.Store.Events()); !slices.Contains(got, "message.unpinned "+chat.ChannelTopic(c.ID)) {
		t.Errorf("deleting a pinned message told %v", got)
	}
	if err := h.service.Pin(ada, more); err != nil {
		t.Errorf("the deleted message still holds its pin: %v", err)
	}
}

func TestSavedMessagesArePrivateAndFollowReadAccess(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	private := h.Channel(ada, "plans", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, private.ID, bobID); err != nil {
		t.Fatal(err)
	}
	public := h.Channel(ada, "general", chat.KindPublic)
	secret, open := h.Post(ada, private.ID, "secret"), h.Post(ada, public.ID, "open")
	h.Store.Events()

	for _, id := range []uuid.UUID{secret.ID, open.ID, open.ID} {
		if err := h.service.Save(bob, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := chattest.Topics(h.Store.Events()); len(got) != 2 || got[0] != "message.saved "+chat.UserTopic(bobID) {
		t.Errorf("events %v, want one per new save on bob's topic", got)
	}
	page, err := h.service.SavedMessages(bob, uuid.UUID{}, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Message.Markdown != "open" || page.Next == (uuid.UUID{}) {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	if mine, _ := h.service.SavedMessages(ada, uuid.UUID{}, 0); len(mine.Items) != 0 {
		t.Errorf("ada sees bob's saves: %+v", mine.Items)
	}

	if err := h.Channels.RemoveMember(ada, private.ID, bobID); err != nil {
		t.Fatal(err)
	}
	all, _ := h.service.SavedMessages(bob, uuid.UUID{}, 0)
	if len(all.Items) != 1 || all.Items[0].Message.ID != open.ID {
		t.Errorf("after leaving, saves = %+v", all.Items)
	}
	if err := h.service.Unsave(bob, secret.ID); err != nil {
		t.Errorf("unsave of a channel one left: %v", err)
	}
	if err := h.service.Unsave(bob, secret.ID); err != nil {
		t.Errorf("a second unsave: %v", err)
	}
	if err := h.service.Save(bob, secret.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("saved a message of a channel one may not read: %v", err)
	}
}

// A message says whether the reader saved it, whatever its age, so no
// client derives it from the newest saves.
func TestAMessageSaysWhetherTheReaderSavedIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "keep me")
	if err := h.service.Save(bob, m.ID); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]bool{"bob": true, "ada": false} {
		ctx := map[string]context.Context{"bob": bob, "ada": ada}[who]
		page, err := h.History.Messages(ctx, c.ID, uuid.UUID{}, 10)
		if err != nil || len(page.Items) != 1 || page.Items[0].Saved != want {
			t.Errorf("%s reads %+v, %v; want saved %t", who, page.Items, err, want)
		}
	}
}
