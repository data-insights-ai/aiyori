// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package acknowledging_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAMemberAcknowledgesAMessageThatAsksOnce(t *testing.T) {
	h := chattest.NewStack(t)
	acks := acknowledging.New(h.Service, h.Store)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	asks, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "Read the policy", Priority: chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}})
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	for range 2 {
		if err := acks.Acknowledge(bob, asks.ID); err != nil {
			t.Fatal(err)
		}
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.MessageAcknowledged || ev[0].UserID != bobID || ev[0].Topic != chat.ChannelTopic(c.ID) {
		t.Errorf("events = %+v, want one message.acknowledged", ev)
	}
	m, err := h.Service.Message(ada, asks.ID)
	if err != nil || m.Priority.Level != chat.PriorityUrgent || len(m.Acknowledgements) != 1 ||
		m.Acknowledgements[0].UserID != bobID || !m.Acknowledgements[0].At.Equal(h.Now) {
		t.Fatalf("message = %+v, %v", m, err)
	}

	if err := acks.Unacknowledge(bob, asks.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := h.Service.Message(ada, asks.ID); len(m.Acknowledgements) != 0 || m.Acknowledgements == nil {
		t.Errorf("after taking it back: %+v, want an empty list", m.Acknowledgements)
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.MessageUnacknowledged {
		t.Errorf("events = %+v, want message.unacknowledged", ev)
	}

	plain := h.Post(ada, c.ID, "lunch?")
	if err := acks.Acknowledge(bob, plain.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("acknowledging a message that asks for none: %v, want conflict", err)
	}
	outsider, _ := h.Member()
	if err := acks.Acknowledge(outsider, asks.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a reader who is no member: %v, want forbidden", err)
	}
}

func TestOnlyAThreadsFirstMessageHasAPriority(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "plan")
	_, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID, Priority: chat.Priority{Level: chat.PriorityImportant}})
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply with a priority: %v, want invalid input", err)
	}
	_, err = h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "x", Priority: chat.Priority{Level: "critical"}})
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown level: %v, want invalid input", err)
	}
}

// Taking an acknowledgement back from a deleted held message tells
// nobody, as for any deleted message, and the hold keeps it.
func TestAnAcknowledgementOfADeletedHeldMessageIsTakenBackQuietly(t *testing.T) {
	h := chattest.NewStack(t)
	acks := acknowledging.New(h.Service, h.Store)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	asks, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "Read the policy", Priority: chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := acks.Acknowledge(ada, asks.ID); err != nil {
		t.Fatal(err)
	}
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}}}
	if err := h.Messages.Delete(ada, asks.ID); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	if err := acks.Unacknowledge(ada, asks.ID); err != nil {
		t.Fatal(err)
	}
	if ev := h.Store.Events(); len(ev) != 0 {
		t.Errorf("events %+v", ev)
	}
	if kept, _ := h.Store.HeldPartsOf(t.Context(), []uuid.UUID{asks.ID}); len(kept.Acknowledgements[asks.ID]) != 1 {
		t.Errorf("kept for the hold: %+v", kept)
	}
}
