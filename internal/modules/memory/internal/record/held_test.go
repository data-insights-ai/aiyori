// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// exported is what the hold's export holds of the channel's record.
func exported(t *testing.T, h *memorytest.Harness, hold chat.Hold, channelID uuid.UUID) []record.HeldEntry {
	t.Helper()
	items, err := record.NewHeld(h.Service, h.Records).HeldItems(t.Context(), hold, channelID)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]record.HeldEntry, len(items))
	for i, item := range items {
		out[i] = item.Value.(record.HeldEntry)
	}
	return out
}

// checkVersions checks an exported entry's states, oldest first, and that
// by replaced the first.
func checkVersions(t *testing.T, e record.HeldEntry, by uuid.UUID, want ...string) {
	t.Helper()
	var texts []string
	for _, v := range e.Versions {
		texts = append(texts, string(v.State)+": "+v.Text)
	}
	if !slices.Equal(texts, want) {
		t.Errorf("versions %v, want %v", texts, want)
	}
	if r := e.Versions[0].Replaced; r == nil || r.By != by {
		t.Errorf("who replaced the first state: %+v", r)
	}
}

// While a hold covers an entry, every state it had before a change stays
// for the hold, in its export, whoever changed or removed it; the
// channel's readers see only what the record is now. The release drops
// what was kept.
func TestAHoldKeepsWhatTheRecordWas(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	general := h.Channel(ada, "general")
	random := h.Channel(ada, "random")
	said := h.Post(ada, general.ID, "we ship on Friday")
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{general.ID}}
	h.Holds.Now = chat.Held{hold}
	e := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Ship on Friday", MessageID: said.ID})
	free := h.Propose(ada, random.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Free", MessageID: h.Post(ada, random.ID, "free").ID})
	text := "Ship on Monday"
	for _, id := range []uuid.UUID{e.ID, free.ID} {
		if _, err := h.Record.Confirm(ada, id, memory.Change{}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Record.Update(ada, id, memory.Change{Text: &text}); err != nil {
			t.Fatal(err)
		}
	}
	h.Now = h.Now.Add(time.Hour)
	if err := h.Record.Delete(ada, e.ID); err != nil {
		t.Fatal(err)
	}

	if page, err := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0); err != nil || len(page.Items) != 0 {
		t.Errorf("the channel still shows the removed entry: %+v, %v", page.Items, err)
	}
	got := exported(t, h, hold, general.ID)
	if len(got) != 1 || got[0].ID != e.ID || got[0].MessageID != said.ID || got[0].ProposedBy != adaID {
		t.Fatalf("exported %+v", got)
	}
	checkVersions(t, got[0], adaID, "proposed: Ship on Friday", "confirmed: Ship on Friday", "confirmed: Ship on Monday")
	if r := got[0].Removed; r == nil || r.By != adaID || !r.At.Equal(h.Now) {
		t.Errorf("who removed it: %+v", r)
	}
	if kept, err := h.Store.KeptEntries(t.Context(), memory.KeptFilter{Channel: random.ID}, uuid.UUID{}, 10); err != nil || len(kept) != 0 {
		t.Errorf("kept of a channel no hold names: %+v, %v", kept, err)
	}

	if err := h.Service.ReleaseKept(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := exported(t, h, hold, general.ID); len(got) != 1 {
		t.Errorf("the sweep under the hold removed what it keeps: %+v", got)
	}
	h.Holds.Now = nil
	if err := h.Service.ReleaseKept(t.Context()); err != nil {
		t.Fatal(err)
	}
	if kept, err := h.Store.KeptEntries(t.Context(), memory.KeptFilter{}, uuid.UUID{}, 10); err != nil || len(kept) != 0 {
		t.Errorf("after the release: %+v, %v", kept, err)
	}
}

// Retention leaves a confirmed entry whose message was deleted while a
// hold names its channel, and one a custodian confirmed elsewhere; the
// hold's export has both, within its days only.
func TestRetentionLeavesWhatAHoldCoversWithoutAMessage(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	general, random := h.Channel(ada, "general", bobID), h.Channel(ada, "random", bobID)
	decide := func(by, channelID uuid.UUID, deleted bool) memory.Entry {
		t.Helper()
		said := h.Post(ada, channelID, "we use Go")
		e := h.Propose(ada, channelID, memory.NewEntry{Kind: memory.KindDecision, Text: "We use Go", MessageID: said.ID})
		who := ada
		if by == bobID {
			who = bob
		}
		if _, err := h.Record.Confirm(who, e.ID, memory.Change{}); err != nil {
			t.Fatal(err)
		}
		if deleted {
			if err := h.Record.ForgetMessage(t.Context(), said.ID); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	unlinked, bobs, free := decide(uuid.UUID{}, general.ID, true), decide(bobID, random.ID, false), decide(uuid.UUID{}, random.ID, true)
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{general.ID}, Custodians: []uuid.UUID{bobID}}
	h.Holds.Now = chat.Held{hold}
	h.Now = h.Now.Add(48 * time.Hour)
	if n, err := h.Record.Expire(t.Context(), memory.Expiry{Before: h.Now}); err != nil || n != 1 {
		t.Fatalf("expired %d, %v; want only the free one", n, err)
	}
	if _, err := h.Store.Entry(t.Context(), free.ID); err == nil {
		t.Error("the entry no hold covers stayed")
	}
	for channelID, want := range map[uuid.UUID]memory.Entry{general.ID: unlinked, random.ID: bobs} {
		if got := exported(t, h, hold, channelID); len(got) != 1 || got[0].ID != want.ID {
			t.Errorf("exported %+v, want %v", got, want.ID)
		}
	}
	later := hold
	later.From = h.Now
	if got := exported(t, h, later, general.ID); len(got) != 0 {
		t.Errorf("exported from before the hold's days: %+v", got)
	}
	held := record.NewHeld(h.Service, h.Records)
	ids, err := held.HeldConversations(t.Context(), hold)
	if want := slices.SortedFunc(slices.Values([]uuid.UUID{general.ID, random.ID}), uuid.UUID.Compare); err != nil || !slices.Equal(ids, want) {
		t.Errorf("conversations %v, %v", ids, err)
	}
}

// A deleted message whose proposal a custodian made takes the proposal
// with it, for the hold it stays; the custodian's erasure counts it.
func TestAProposalOfACustodianStaysForTheHoldWhenItsMessageGoes(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	general := h.Channel(ada, "general", bobID)
	said := h.Post(ada, general.ID, "who writes the notes?")
	h.Propose(bob, general.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "Who writes the notes?", MessageID: said.ID})
	hold := chat.Hold{ID: uuid.NewV7(), Custodians: []uuid.UUID{bobID}}
	h.Holds.Now = chat.Held{hold}
	if err := h.Record.ForgetMessage(t.Context(), said.ID); err != nil {
		t.Fatal(err)
	}
	if got := exported(t, h, hold, general.ID); len(got) != 1 || got[0].Removed == nil || got[0].Removed.By != (uuid.UUID{}) {
		t.Fatalf("exported %+v", got)
	}
	if kept, err := h.Record.ErasePerson(t.Context(), bobID); err != nil || kept != 1 {
		t.Errorf("the erasure kept %d, %v; want the kept proposal counted", kept, err)
	}
	h.Holds.Now = nil
	if kept, err := h.Record.ErasePerson(t.Context(), bobID); err != nil || kept != 0 {
		t.Errorf("after the release the erasure kept %d, %v", kept, err)
	}
	if got := exported(t, h, hold, general.ID); len(got) != 0 {
		t.Errorf("after the release: %+v", got)
	}
}
