// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// A visitor's erasure removes the entries naming it, those of its
// messages and every entry of its channels; others' entries stay. In demo
// mode a person changes only entries proposed by or for them.
func TestErasingAVisitorsEntries(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	visitor, visitorID := h.Person()
	general := h.Channel(ada, "general", visitorID)
	own := h.Channel(visitor, "visitors", adaID)
	adas := h.Post(ada, general.ID, "ada says")
	said := h.Post(visitor, general.ID, "the visitor says")
	kept := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Ada's", MessageID: adas.ID})
	mine := h.Propose(visitor, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "The visitor's", MessageID: adas.ID})
	h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "From the visitor's message", MessageID: said.ID})
	inOwn := h.Post(visitor, own.ID, "in its channel")
	h.Propose(ada, own.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "In the visitor's channel", MessageID: inOwn.ID})

	demo := memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders, memory.WithDemo(), memory.WithHolds(h.Records))
	demoRecord := memorytest.PartsOf(demo).Record
	text := "changed"
	if _, err := demoRecord.Update(visitor, kept.ID, memory.Change{Text: &text}); !errors.Is(err, memory.ErrForbidden) {
		t.Errorf("a visitor changed Ada's entry: %v", err)
	}
	if _, err := demoRecord.Update(visitor, mine.ID, memory.Change{Text: &text}); err != nil {
		t.Errorf("a visitor's own entry: %v", err)
	}

	before := len(h.Store.Events())
	if err := demo.EraseVisitor(t.Context(), visitorID, []uuid.UUID{said.ID}, []uuid.UUID{own.ID}); err != nil {
		t.Fatal(err)
	}
	// Both channels are told once, in the order of their ids, whatever
	// order the entries went in: each telling holds the channel's position
	// until the erasure commits (ADR 0032).
	var told []uuid.UUID
	for _, e := range h.Store.Events()[before:] {
		if e.Type == memory.EntriesChanged {
			told = append(told, e.ChannelID)
		}
	}
	if len(told) != 2 || told[0].Compare(told[1]) >= 0 {
		t.Errorf("the channels were told as %v, want both once and in the order of their ids", told)
	}
	for _, c := range []uuid.UUID{general.ID, own.ID} {
		page, err := h.Record.Entries(ada, c, memory.Filter{}, uuid.UUID{}, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if c == general.ID {
			want = 1
		}
		if len(page.Items) != want || want == 1 && page.Items[0].ID != kept.ID {
			t.Errorf("entries left in %v: %+v", c, page.Items)
		}
	}
}

// Others' entries a visitor only confirmed or owns stay after its
// erasure; ErasePerson then drops its id and the owner's reminder. In
// demo mode the visitor confirms them only as proposed, without edits.
func TestAVisitorsErasureKeepsOthersEntries(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	visitor, visitorID := h.Person()
	general := h.Channel(ada, "general", visitorID)
	said := h.Post(ada, general.ID, "ada says")
	demo := memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders,
		memory.WithClock(func() time.Time { return h.Now }), memory.WithDemo(), memory.WithHolds(h.Records))
	demoRecord := memorytest.PartsOf(demo).Record

	confirmed := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Ada's decision", MessageID: said.ID})
	text := "the visitor's words"
	if _, err := demoRecord.Confirm(visitor, confirmed.ID, memory.Change{Text: &text}); !errors.Is(err, memory.ErrForbidden) {
		t.Errorf("a visitor confirmed Ada's entry with its edits: %v", err)
	}
	if _, err := demoRecord.Confirm(visitor, confirmed.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	due := h.Now.Add(24 * time.Hour)
	owned := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindActionItem, Text: "Ada's item", MessageID: said.ID, OwnerID: visitorID, DueAt: due})
	if _, err := h.Record.Confirm(ada, owned.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}

	if err := demo.EraseVisitor(t.Context(), visitorID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Record.ErasePerson(t.Context(), visitorID); err != nil {
		t.Fatal(err)
	}
	page, err := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("Ada's entries after the visitor's erasure: %+v, %v", page.Items, err)
	}
	for _, e := range page.Items {
		if e.ConfirmedBy == visitorID || e.OwnerID == visitorID || e.ReminderID != (uuid.UUID{}) {
			t.Errorf("an entry still names the visitor: %+v", e)
		}
	}
}
