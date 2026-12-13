// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// A demo visitor leaves nothing: its messages and the threads it started,
// its replies and reactions in others' threads, its files and its
// channel, emptied and archived under a neutral name. What others wrote
// elsewhere stays.
func TestErasingAVisitorLeavesNothingOfTheVisit(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	visitor, visitorID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(visitor, general.ID); err != nil {
		t.Fatal(err)
	}
	kept := h.Post(ada, general.ID, "ada's own")
	started := h.Post(visitor, general.ID, "the visitor's thread")
	answer := h.Reply(ada, started, "an answer in the visitor's thread", false)
	reply := h.Reply(visitor, kept, "the visitor's reply", false)
	if err := h.reactions.React(visitor, kept.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	unsent := h.Upload(visitor, general.ID, "notes.txt", "secret")
	own := h.Channel(visitor, "visitor-secrets", chat.KindPublic)
	h.Post(visitor, own.ID, "in its own channel")

	trace, err := h.service.VisitorTrace(t.Context(), visitorID)
	if err != nil {
		t.Fatal(err)
	}
	checkTrace(t, trace, []uuid.UUID{started.ID, answer.ID, reply.ID}, kept.ID, own.ID, general.ID)

	if err := h.service.EraseVisitor(t.Context(), visitorID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []chat.MessageView{started, answer, reply} {
		if _, err := h.History.History(ada, id.ID); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("a message of the visit is still there: %v", err)
		}
	}
	if _, err := h.History.History(ada, kept.ID); err != nil {
		t.Errorf("ada's message is gone: %v", err)
	}
	if left, _ := h.service.ReactionsBy(t.Context(), visitorID); len(left) != 0 {
		t.Errorf("the visitor's reactions stay: %v", left)
	}
	if a, _ := h.Store.AttachmentByID(t.Context(), unsent.ID); a.DeletedAt == nil {
		t.Error("the visitor's unsent file is not released")
	}
	c, _ := h.Store.ChannelByID(t.Context(), own.ID)
	if c.Name == "visitor-secrets" || c.ArchivedAt == nil {
		t.Errorf("the visitor's channel keeps its name or is open: %+v", c)
	}
	if _, err := h.Store.Member(t.Context(), general.ID, visitorID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the visitor is still a member: %v", err)
	}
	// Running again finds nothing more and fails on nothing.
	if err := h.service.EraseVisitor(t.Context(), visitorID); err != nil {
		t.Errorf("a second run: %v", err)
	}
}

// checkTrace checks that trace holds the messages gone, not kept, the
// visitor's channel as created and general as touched.
func checkTrace(t *testing.T, trace records.VisitorTrace, gone []uuid.UUID, kept, own, general uuid.UUID) {
	t.Helper()
	for _, id := range gone {
		if !slices.Contains(trace.Messages, id) {
			t.Errorf("the trace misses %v", id)
		}
	}
	if slices.Contains(trace.Messages, kept) || !slices.Equal(trace.Created, []uuid.UUID{own}) || !slices.Contains(trace.Touched, general) {
		t.Errorf("trace %+v", trace)
	}
}

// A demo visitor's erasure keeps what a legal hold covers, as every
// removal does: its message in a held channel with its reaction there, and
// its thread elsewhere in which a custodian replied. The rest goes, and
// the erasure ends although the held messages are still the visitor's.
func TestErasingAVisitorKeepsWhatAHoldCovers(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	visitor, visitorID := h.Member()
	held := h.Channel(ada, "held", chat.KindPublic)
	other := h.Channel(ada, "other", chat.KindPublic)
	for _, c := range []chat.ChannelView{held, other} {
		if _, err := h.Channels.Join(visitor, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	inHeld := h.Post(visitor, held.ID, "in the held channel")
	answered := h.Post(visitor, other.ID, "a thread a custodian answers")
	custodian := h.Reply(ada, answered, "the custodian's reply", false)
	gone := h.Post(visitor, other.ID, "no hold covers this")
	if err := h.reactions.React(visitor, inHeld.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{adaID}, Channels: []uuid.UUID{held.ID}}}
	if trace, err := h.service.VisitorTrace(t.Context(), visitorID); err != nil || len(trace.Messages) != 2 || !slices.Contains(trace.Messages, gone.ID) {
		t.Errorf("the trace %v, %v; want the unheld message and the line that they joined there", trace.Messages, err)
	}

	for range 2 { // a second run finds the held messages again and leaves them
		if err := h.service.EraseVisitor(t.Context(), visitorID); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []chat.MessageView{inHeld, answered, custodian} {
		if _, err := h.History.History(ada, m.ID); err != nil {
			t.Errorf("a held message went: %v", err)
		}
	}
	if _, err := h.History.History(ada, gone.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message no hold covers stays: %v", err)
	}
	if left, _ := h.service.ReactionsBy(t.Context(), visitorID); len(left) != 0 {
		t.Errorf("the visitor's reactions in the chat: %v", left)
	}
	if kept, _ := h.Store.HeldPartsOf(t.Context(), []uuid.UUID{inHeld.ID, answered.ID, custodian.ID}); len(kept.Reactions) != 1 {
		t.Errorf("the visitor's reaction on a held message, kept: %+v", kept.Reactions)
	}
}
