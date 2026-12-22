// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// people is identity as the sweep asks it: the erased accounts it lists,
// which it finds by id no more, and the living accounts it knows.
type people struct {
	erased []uuid.UUID
	known  []identity.User
}

func (p people) ErasedAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids := slices.DeleteFunc(slices.Clone(p.erased), func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids[:min(limit, len(ids))], nil
}

func (p people) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	var out []identity.User
	for _, u := range p.known {
		if slices.Contains(ids, u.ID) {
			out = append(out, u)
		}
	}
	return out, nil
}

// named proposes, as each of the people, an entry on a message of theirs
// in a channel they all post in, and returns the entries.
func named(t *testing.T, h *memorytest.Harness, n int) (ids []uuid.UUID, entries []memory.Entry, channel uuid.UUID) {
	t.Helper()
	var ctxs []context.Context
	for range n {
		ctx, id := h.Person()
		ctxs, ids = append(ctxs, ctx), append(ids, id)
	}
	c := h.Channel(ctxs[0], "general", ids[1:]...)
	for _, ctx := range ctxs {
		said := h.Post(ctx, c.ID, "we ship")
		entries = append(entries, h.Propose(ctx, c.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "Ship", MessageID: said.ID}))
	}
	return ids, entries, c.ID
}

// proposer is who an entry names as its proposer now.
func proposer(t *testing.T, h *memorytest.Harness, e memory.Entry) uuid.UUID {
	t.Helper()
	got, err := h.Store.Entry(t.Context(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got.ProposedBy
}

// The erasures of five people a hold covers keep their names; the sweep
// under the hold keeps them too, and once the hold is released it reads
// identity's erased accounts two at a time and erases all five names, but
// not a living person's.
func TestTheSweepErasesTheNamesAReleasedHoldKeptPageByPage(t *testing.T) {
	h := memorytest.NewHarness(t)
	ids, entries, channel := named(t, h, 6)
	gone, ada := ids[:5], ids[5]
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{channel}}}
	for _, id := range gone {
		kept, err := h.Record.ErasePerson(t.Context(), id)
		if err != nil || kept != 1 {
			t.Fatalf("erasure under the hold kept %d, %v", kept, err)
		}
	}
	memory.SetSweepPage(h.Record.Service, 2)
	identityNow := people{erased: gone}

	err := h.Record.ForgetErased(t.Context(), identityNow)
	if err != nil {
		t.Fatal(err)
	}
	for i := range gone {
		if got := proposer(t, h, entries[i]); got != gone[i] {
			t.Errorf("under the hold the entry names %v, want %v", got, gone[i])
		}
	}
	h.Holds.Now = nil
	err = h.Record.ForgetErased(t.Context(), identityNow)
	if err != nil {
		t.Fatal(err)
	}
	for i := range gone {
		if got := proposer(t, h, entries[i]); got != (uuid.UUID{}) {
			t.Errorf("after the release the entry names %v", got)
		}
	}
	if got := proposer(t, h, entries[5]); got != ada {
		t.Errorf("the living person's entry names %v", got)
	}
}

// A demo instance deletes an erased visitor's account for good: its sweep
// also finds the names identity no longer knows, over more than one page,
// and leaves a person still here. Elsewhere the sweep reads identity's list
// alone.
func TestADemoSweepErasesTheVisitorsIdentityDeleted(t *testing.T) {
	h := memorytest.NewHarness(t)
	ids, entries, _ := named(t, h, 4)
	visitors, ada := ids[:3], ids[3]
	identityNow := people{known: []identity.User{{ID: ada, Kind: identity.KindPerson, Email: "ada@example.org"}}}
	noHolds := func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

	elsewhere := memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders, memory.WithHolds(memorytest.HeldMessages(noHolds)))
	err := elsewhere.ForgetErased(t.Context(), identityNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := proposer(t, h, entries[0]); got != visitors[0] {
		t.Errorf("a sweep that is no demo's erased %v", visitors[0])
	}
	demo := memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders, memory.WithHolds(memorytest.HeldMessages(noHolds)), memory.WithDemo())
	memory.SetSweepPage(demo, 2)
	err = demo.ForgetErased(t.Context(), identityNow)
	if err != nil {
		t.Fatal(err)
	}
	for i := range visitors {
		if got := proposer(t, h, entries[i]); got != (uuid.UUID{}) {
			t.Errorf("the demo's sweep left the visitor's name %v", got)
		}
	}
	if got := proposer(t, h, entries[3]); got != ada {
		t.Errorf("the living person's entry names %v", got)
	}
}

// Without identity the sweep refuses rather than keep erased accounts
// named unnoticed.
func TestTheSweepRefusesWithoutIdentity(t *testing.T) {
	h := memorytest.NewHarness(t)
	err := h.Record.ForgetErased(t.Context(), nil)
	if err == nil {
		t.Error("a sweep without identity")
	}
}

// Without an answer on holds the erasure and the sweep fail and leave a
// name on an entry of a message, which a hold might keep.
func TestTheErasureAndTheSweepFailClosedWithoutHolds(t *testing.T) {
	h := memorytest.NewHarness(t)
	ids, entries, _ := named(t, h, 1)
	unwired := memory.NewService(h.Store, h.ChatParts, h.Accounts, h.Reminders)

	_, err := unwired.ErasePerson(t.Context(), ids[0])
	if err == nil {
		t.Error("an erasure without an answer on holds")
	}
	err = unwired.ForgetErased(t.Context(), people{erased: ids})
	if err == nil {
		t.Error("a sweep without an answer on holds")
	}
	if got := proposer(t, h, entries[0]); got != ids[0] {
		t.Errorf("the entry names %v after both, want %v", got, ids[0])
	}
}
