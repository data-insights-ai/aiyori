// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// changed is a private channel of ada's with a message, a reply in its
// thread and an edit of the message, and the positions their events took.
func changed(t *testing.T) (h *chattest.Stack, ada context.Context, channelID, first, reply uuid.UUID, seqs []int64) {
	t.Helper()
	h = chattest.NewStack(t)
	ada, _ = h.Member()
	c := h.Channel(ada, "plans", chat.KindPrivate)
	h.Store.Events()
	root := h.Post(ada, c.ID, "one")
	answer, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "two", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Edit(ada, root.ID, new("one!")); err != nil {
		t.Fatal(err)
	}
	for _, e := range h.Store.Events() {
		if e.Positioned() {
			seqs = append(seqs, e.Seq)
		}
	}
	return h, ada, c.ID, root.ID, answer.ID, seqs
}

func TestAConversationsChangesAreKeptAtThePositionsTheirEventsCarry(t *testing.T) {
	h, ada, channelID, first, reply, seqs := changed(t)
	all, err := h.Changes.Of(ada, channelID, 0, 0)
	if err != nil || all.Reset || len(all.Items) != len(seqs) || all.Seq != seqs[len(seqs)-1] {
		t.Fatalf("all changes: %+v, %v; the events took %v", all, err, seqs)
	}
	for i, item := range all.Items {
		if item.Seq != seqs[i] || item.Seq != seqs[0]+int64(i) {
			t.Errorf("change %d has position %d; the events took %v, without a gap", i, item.Seq, seqs)
		}
	}
	want := []changes.Change{
		{Seq: all.Seq - 1, Kind: chat.MessagePosted, MessageID: reply, ThreadRootID: first},
		{Seq: all.Seq, Kind: chat.MessageEdited, MessageID: first},
	}
	if got := all.Items[len(all.Items)-2:]; got[0] != want[0] || got[1] != want[1] {
		t.Errorf("the last changes are %+v, want the reply in its thread and the edit: %+v", got, want)
	}
}

func TestChangesAreReadFromAPositionByWhoReadsTheConversation(t *testing.T) {
	h, ada, channelID, first, _, seqs := changed(t)
	head := seqs[len(seqs)-1]
	// From a position: only what came after, and a limit cuts the rest off.
	if rest, _ := h.Changes.Of(ada, channelID, head-1, 0); len(rest.Items) != 1 || rest.Items[0].Kind != chat.MessageEdited || rest.Items[0].MessageID != first {
		t.Errorf("after %d: %+v, want the edit alone", head-1, rest.Items)
	}
	if page, _ := h.Changes.Of(ada, channelID, 0, 1); len(page.Items) != 1 || page.Seq != head {
		t.Errorf("one of them: %+v, want one change and the position now", page)
	}
	if none, _ := h.Changes.Of(ada, channelID, head, 0); len(none.Items) != 0 || none.Reset {
		t.Errorf("at the position: %+v, want nothing", none)
	}
	// A position the conversation never had resets the caller.
	if past, _ := h.Changes.Of(ada, channelID, head+1, 0); !past.Reset || len(past.Items) != 0 || past.Seq != head {
		t.Errorf("past the position: %+v, want a reset to it", past)
	}
	// Who cannot read the conversation cannot read its changes.
	eve, _ := h.Member()
	if _, err := h.Changes.Of(eve, channelID, 0, 0); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider: %v, want not found", err)
	}
}
