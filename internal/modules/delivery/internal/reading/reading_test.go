// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading_test

import (
	"context"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/reading"
)

// A window has an unread message when someone else posted one in it that
// the person has not read, however much they or others wrote after it.
func TestUnreadInLooksAtTheWindowOnly(t *testing.T) {
	h := chattest.NewStack(t)
	ada, me := h.Member()
	ben, benID := h.Member()
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{benID})
	if err != nil {
		t.Fatal(err)
	}
	start := h.Now
	at := func(minute int) time.Time { return start.Add(time.Duration(minute) * time.Minute) }
	post := func(as context.Context, minute int) chat.MessageView {
		h.Now = at(minute)
		m, err := h.Messages.Post(as, dm.ID, chat.NewMessage{ID: chat.IDAfter(h.Now), Markdown: strconv.Itoa(minute)})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	first := post(ben, 1)
	for minute := 10; minute < 40; minute++ { // more than one page of ben's after the window
		post(ben, minute)
	}
	m := reading.Messages{Service: h.Messages, History: h.History}
	in := func(since, until int) bool {
		t.Helper()
		got, err := m.UnreadIn(ada, me, dm.ID, at(since), at(until))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !in(0, 5) || in(1, 9) || in(-5, 0) {
		t.Errorf("around the first: %v, %v, %v", in(0, 5), in(1, 9), in(-5, 0))
	}
	if err := h.Reading.MarkRead(ada, dm.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if in(0, 5) || !in(0, 12) {
		t.Errorf("the first read: %v, %v", in(0, 5), in(0, 12))
	}
	for minute := 50; minute < 80; minute++ {
		post(ada, minute)
	}
	if in(45, 90) {
		t.Error("their own messages count")
	}
	eve, eveID := h.Member()
	if got, err := m.UnreadIn(eve, eveID, dm.ID, at(0), at(5)); err != nil || got {
		t.Errorf("someone outside: %v, %v", got, err)
	}
}
