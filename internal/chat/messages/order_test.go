// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A post that waited for its channel gets its id after the wait: above
// what others posted meanwhile, so nobody who read those has it as read.
func TestAPostThatWaitedStandsAboveWhatCameMeanwhile(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	var meanwhile uuid.UUID
	h.Store.OnLock(func(chat.Store, uuid.UUID) { meanwhile = uuid.NewV7() })
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "waited"})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID.Compare(meanwhile) <= 0 {
		t.Errorf("the message %s stands below %s, posted while it waited", m.ID, meanwhile)
	}
}
