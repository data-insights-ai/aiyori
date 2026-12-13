// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package acknowledging_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A poster asks readers to acknowledge an announcement, and a reader who
// may neither react nor reply acknowledges it.
func TestReadersAcknowledgeAnAnnouncement(t *testing.T) {
	h := chattest.NewStack(t)
	acks := acknowledging.New(h.Service, h.Store)
	owner, reader, c := h.Announced(chat.Posting{})
	asks, err := h.Messages.Post(owner, c.ID, chat.NewMessage{
		Markdown: "Read the new policy", Priority: chat.Priority{Level: chat.PriorityImportant, RequestAck: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := acks.Acknowledge(reader, asks.ID); err != nil {
		t.Fatalf("a reader acknowledges: %v", err)
	}
	if m, err := h.Service.Message(owner, asks.ID); err != nil || len(m.Acknowledgements) != 1 {
		t.Errorf("message = %+v, %v", m, err)
	}
}
