// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// A module that fixed an entry's id proposes it once, however often it
// asks: a retried job finds the entry it proposed. The id is the entry's
// in its channel alone.
func TestAnEntryOfAFixedIDIsProposedOnce(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	general := h.Channel(ada, "general")
	said := h.Post(ada, general.ID, "We ship on Friday.")
	in := memory.Proposal{ChannelID: general.ID, Entries: []memory.NewEntry{
		{ID: uuid.NewV7(), Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: said.ID},
	}}
	first, err := h.Record.Propose(ada, in)
	if err != nil || first[0].ID != in.Entries[0].ID {
		t.Fatalf("first = %+v, %v; want the fixed id", first, err)
	}
	in.Entries[0].Text = "We ship on Monday"
	again, err := h.Record.Propose(ada, in)
	if err != nil || again[0].ID != first[0].ID || again[0].Text != "We ship on Friday" {
		t.Errorf("again = %+v, %v; want the first entry", again, err)
	}
	page, err := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 {
		t.Errorf("entries %+v, %v; want one", page.Items, err)
	}
	random := h.Channel(ada, "random")
	there := h.Post(ada, random.ID, "We ship on Friday.")
	in.ChannelID, in.Entries[0].MessageID = random.ID, there.ID
	if _, err := h.Record.Propose(ada, in); !errors.Is(err, memory.ErrConflict) {
		t.Errorf("the id in another channel: %v; want a conflict", err)
	}
}
