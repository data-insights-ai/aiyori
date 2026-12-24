// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// The search finds an entry once a person confirmed it, for who reads its
// channel.
func TestTheSearchFindsConfirmedEntriesWhereTheCallerReads(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	eve, _ := h.Person()
	team := h.Channel(ada, "team")
	said := h.Post(ada, team.ID, "so be it")
	e := h.Propose(ada, team.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Launch on Friday", MessageID: said.ID})
	searches := search.New(h.Chats, h.ChatStore)
	searches.SetTexts(func() []search.Texts { return []search.Texts{h.Record} })
	find := func(ctx context.Context) []search.TextResult {
		t.Helper()
		page, err := searches.Search(ctx, "launch", search.Newest, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		return page.Texts
	}
	if got := find(ada); len(got) != 0 {
		t.Errorf("a proposal that waits is found: %+v", got)
	}
	if _, err := h.Record.Confirm(ada, e.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	got := find(ada)
	if len(got) != 1 || got[0].ID != e.ID || got[0].EntryKind != string(memory.KindDecision) || got[0].MessageID != said.ID || got[0].Block != nil {
		t.Errorf("ada finds %+v", got)
	}
	if got := find(eve); len(got) != 0 {
		t.Errorf("eve finds %+v", got)
	}
}
