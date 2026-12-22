// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package acknowledging_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A removal that commits after an acknowledgement's checks, and before it
// writes, refuses it: who left the channel acknowledges nothing there.
func TestAMemberRemovedMeanwhileAcknowledgesNothing(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	asks, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "Read the policy", Priority: chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}})
	if err != nil {
		t.Fatal(err)
	}
	h.RemoveOnWrite(c.ID, bobID)
	if err := acknowledging.New(h.Service, h.Store).Acknowledge(bob, asks.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("bob, removed, acknowledges: %v, want ErrNotFound", err)
	}
	if m, err := h.Service.Message(ada, asks.ID); err != nil || len(m.Acknowledgements) != 0 {
		t.Errorf("acknowledgements %+v, %v; want none", m.Acknowledgements, err)
	}
}
