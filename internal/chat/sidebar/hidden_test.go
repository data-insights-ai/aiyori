// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

func (h *harness) hidden(ctx context.Context, id uuid.UUID) bool {
	h.T.Helper()
	page, err := h.Channels.MyChannels(ctx, uuid.UUID{}, 100, nil)
	if err != nil {
		h.T.Fatal(err)
	}
	for _, c := range page.Items {
		if c.ID == id {
			return c.Hidden()
		}
	}
	h.T.Fatalf("%s is not in the list", id)
	return false
}

func TestAClosedConversationComesBackWithANewMessage(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	h.Post(ada, dm.ID, "hello")
	h.Now = h.Now.Add(time.Minute)
	if err := h.service.Hide(ada, dm.ID); err != nil {
		t.Fatal(err)
	}
	if !h.hidden(ada, dm.ID) || h.hidden(bob, dm.ID) {
		t.Fatal("closed for ada only")
	}
	if e := h.Store.Events(); e[len(e)-1].Type != chat.ChannelsChanged || e[len(e)-1].Topic != chat.UserTopic(adaID) {
		t.Errorf("last event %+v, want channels.changed to ada", e[len(e)-1])
	}
	h.Now = h.Now.Add(time.Minute)
	h.Post(bob, dm.ID, "are you there?")
	if h.hidden(ada, dm.ID) {
		t.Error("a new message did not show it again")
	}
}

func TestOpeningAClosedConversationShowsIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	_, bobID := h.Member()
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.Hide(ada, dm.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID}); err != nil || h.hidden(ada, dm.ID) {
		t.Fatalf("opened again: hidden %v, %v", h.hidden(ada, dm.ID), err)
	}
	if err := h.service.Hide(ada, dm.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Show(ada, dm.ID); err != nil || h.hidden(ada, dm.ID) {
		t.Fatalf("shown: %v", err)
	}
}

func TestAChannelIsLeftNotClosed(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	_, carlaID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if err := h.service.Hide(ada, general.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a channel: %v", err)
	}
	dm, err := h.Channels.OpenDirect(ada, []uuid.UUID{carlaID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.Hide(bob, dm.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("another's conversation: %v", err)
	}
}
