// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

func holdsWords(t *testing.T, s documents.Store) {
	ctx, channel, by := t.Context(), uuid.NewV7(), uuid.NewV7()
	plan, budget := document(channel, by), document(channel, by)
	budget.UpdatedAt = at.Add(time.Minute)
	for _, d := range []documents.Document{plan, budget} {
		if err := insert(ctx, t, s, d, 5); err != nil {
			t.Fatal(err)
		}
	}
	stale := func(want ...uuid.UUID) {
		t.Helper()
		got, err := s.Unindexed(ctx, 5)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("not indexed: %v %v, want %v", got, err, want)
		}
	}
	index := func(d documents.Document, words ...string) {
		t.Helper()
		if err := s.SetWords(ctx, d, words); err != nil {
			t.Fatal(err)
		}
	}
	find := func(change func(*documents.Found), want ...uuid.UUID) {
		t.Helper()
		f := documents.Found{Words: []string{"launch"}, ChannelIDs: []uuid.UUID{channel}, Limit: 5}
		change(&f)
		got, err := s.Find(ctx, f)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%+v finds %v %v, want %v", f, got, err, want)
		}
	}
	stale(budget.ID, plan.ID)
	index(plan, "launch", "friday", "it")
	index(budget, "launches", "money")
	stale()

	find(func(*documents.Found) {}, budget.ID, plan.ID)
	find(func(f *documents.Found) { f.Limit = 1 }, budget.ID)
	find(func(f *documents.Found) { f.Words = []string{"launch", "fri"} }, plan.ID)
	find(func(f *documents.Found) { f.Words = []string{"i"} })
	find(func(f *documents.Found) { f.Words, f.Any = []string{"money", "friday"}, true }, budget.ID, plan.ID)
	find(func(f *documents.Found) { f.Since = budget.UpdatedAt }, budget.ID)
	find(func(f *documents.Found) { f.Until = budget.UpdatedAt }, plan.ID)
	find(func(f *documents.Found) { f.ChannelIDs = []uuid.UUID{uuid.NewV7()} })

	renamed, err := s.Rename(ctx, plan.ID, "Party", by, at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	stale(plan.ID)
	index(plan, "late") // of a version that is no longer the document's
	find(func(f *documents.Found) { f.Words = []string{"late"} })
	index(renamed, "party")
	stale()
	find(func(*documents.Found) {}, budget.ID)
	if err := s.InTx(ctx, func(ctx context.Context, tx documents.Store) error { return tx.Delete(ctx, budget.ID) }); err != nil {
		t.Fatal(err)
	}
	find(func(*documents.Found) {})
}
