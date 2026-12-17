// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// A channel's entries by automation, newest first a page at a time, and
// those of one message: what the web app shows under a message, without
// the whole record.
func TestAutomationsEntriesListNewestFirstAndByMessage(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(adaID)
	general := h.Channel(ada, "general", botID)
	first := h.Post(ada, general.ID, "We ship on Friday.")
	second := h.Post(ada, general.ID, "Who writes the notes?")
	h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "A person's decision", MessageID: first.ID})
	oldest := h.Propose(bot, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: first.ID})
	middle := h.Propose(bot, general.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "Who writes the notes?", MessageID: second.ID})
	newest := h.Propose(bot, general.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "When is the review?", MessageID: second.ID})

	automation := memory.Filter{Automation: true, Newest: true}
	page, err := h.Record.Entries(ada, general.ID, automation, uuid.UUID{}, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != newest.ID || page.Items[1].ID != middle.ID || page.Next != middle.ID {
		t.Fatalf("first page = %+v, %v; want the newest two by automation", page, err)
	}
	rest, err := h.Record.Entries(ada, general.ID, automation, page.Next, 2)
	if err != nil || len(rest.Items) != 1 || rest.Items[0].ID != oldest.ID || rest.Next != (uuid.UUID{}) {
		t.Fatalf("next page = %+v, %v; want the oldest by automation", rest, err)
	}

	ofFirst, err := h.Record.Entries(ada, general.ID, memory.Filter{MessageID: first.ID}, uuid.UUID{}, 0)
	if err != nil || len(ofFirst.Items) != 2 {
		t.Fatalf("entries of the first message = %+v, %v; want the person's and the assistant's", ofFirst.Items, err)
	}
	ofFirstByBot, err := h.Record.Entries(ada, general.ID, memory.Filter{MessageID: first.ID, Automation: true}, uuid.UUID{}, 0)
	if err != nil || len(ofFirstByBot.Items) != 1 || ofFirstByBot.Items[0].ID != oldest.ID {
		t.Fatalf("automation's entries of the first message = %+v, %v", ofFirstByBot.Items, err)
	}
}
