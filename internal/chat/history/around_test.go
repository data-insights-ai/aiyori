// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAPageAroundAMessagePagesBothWays(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	ids := make([]uuid.UUID, 9)
	for i := range ids {
		ids[i] = h.Post(ada, c.ID, strconv.Itoa(i)).ID
	}
	// A reply that stays in its thread is not listed.
	reply, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: ids[4]})
	if err != nil {
		t.Fatal(err)
	}

	page, err := h.History.MessagesAround(ada, c.ID, ids[4], 5)
	if err != nil || !slices.Equal(chattest.Texts(page.Items), []string{"6", "5", "4", "3", "2"}) {
		t.Fatalf("around 4: %v, %v", chattest.Texts(page.Items), err)
	}
	newer, _ := h.History.MessagesAfter(ada, c.ID, page.Prev, 5)
	if !slices.Equal(chattest.Texts(newer.Items), []string{"8", "7"}) || newer.Prev != (uuid.UUID{}) || newer.Next != ids[7] {
		t.Errorf("after: %v, prev %v, next %v", chattest.Texts(newer.Items), newer.Prev, newer.Next)
	}
	first, _ := h.History.MessagesAfter(ada, c.ID, uuid.UUID{}, 3)
	if !slices.Equal(chattest.Texts(first.Items), []string{"2", "1", "0"}) || first.Prev != ids[2] || first.Next != (uuid.UUID{}) {
		t.Errorf("from the oldest: %v, prev %v, next %v", chattest.Texts(first.Items), first.Prev, first.Next)
	}
	older, _ := h.History.Messages(ada, c.ID, page.Next, 5)
	if !slices.Equal(chattest.Texts(older.Items), []string{"1", "0"}) || older.Next != (uuid.UUID{}) {
		t.Errorf("older: %v", chattest.Texts(older.Items))
	}
	end, _ := h.History.MessagesAround(ada, c.ID, ids[8], 5)
	if !slices.Equal(chattest.Texts(end.Items), []string{"8", "7", "6", "5", "4"}) || end.Prev != (uuid.UUID{}) {
		t.Errorf("around the newest, the older fill the page: %v, prev %v", chattest.Texts(end.Items), end.Prev)
	}

	other := h.Channel(ada, "random", chat.KindPublic)
	for name, id := range map[string]uuid.UUID{"a reply in its thread": reply.ID, "no message": uuid.NewV7(), "another channel's": h.Post(ada, other.ID, "x").ID} {
		if _, err := h.History.MessagesAround(ada, c.ID, id, 5); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("around %s: %v", name, err)
		}
	}
	bob, _ := h.Member()
	private := h.Channel(ada, "private", chat.KindPrivate)
	if _, err := h.History.MessagesAround(bob, private.ID, h.Post(ada, private.ID, "x").ID, 5); err == nil {
		t.Error("a non-member read around a private channel's message")
	}
}

func TestAPageAroundAReplyPagesTheThreadBothWays(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	ids := make([]uuid.UUID, 7)
	for i := range ids {
		r, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: strconv.Itoa(i), ThreadRootID: root.ID})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = r.ID
	}

	page, err := h.History.RepliesAround(ada, root.ID, ids[1], 3)
	if err != nil || !slices.Equal(chattest.Texts(page.Items), []string{"2", "1", "0"}) || page.Next != (uuid.UUID{}) {
		t.Fatalf("around reply 1: %v, next %v, %v", chattest.Texts(page.Items), page.Next, err)
	}
	newer, _ := h.History.RepliesAfter(ada, root.ID, page.Prev, 3)
	if !slices.Equal(chattest.Texts(newer.Items), []string{"5", "4", "3"}) || newer.Prev != ids[5] || newer.Next != ids[3] {
		t.Errorf("after: %v, prev %v, next %v", chattest.Texts(newer.Items), newer.Prev, newer.Next)
	}
	for name, id := range map[string]uuid.UUID{"the root": root.ID, "another channel message": h.Post(ada, c.ID, "x").ID} {
		if _, err := h.History.RepliesAround(ada, root.ID, id, 3); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("around %s: %v", name, err)
		}
	}
	if _, err := h.History.RepliesAround(ada, ids[0], ids[1], 3); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply's own thread: %v", err)
	}
}
