// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

// An edit answers with the whole message, as reading it does: its thread,
// reactions, acknowledgements and whether the caller follows it.
func TestAnEditAnswersWithTheWholeMessage(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "Read the plan", Priority: chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}})
	if err != nil {
		t.Fatal(err)
	}
	h.Reply(bob, m, "done", false)
	if err := acknowledging.New(h.Service, h.Store).Acknowledge(bob, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := reactions.New(h.Service, h.Store).React(bob, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Minute)
	edited, err := h.Messages.Edit(ada, m.ID, new("Read the new plan"))
	if err != nil {
		t.Fatal(err)
	}
	read, err := h.Service.Message(ada, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(edited, read) {
		t.Errorf("the edit answers\n%+v\nreading it\n%+v", edited, read)
	}
	if edited.Thread.Replies != 1 || !edited.Following || len(edited.Reactions) != 1 || len(edited.Acknowledgements) != 1 ||
		edited.Markdown != "Read the new plan" {
		t.Errorf("the edit answers %+v", edited)
	}
}
