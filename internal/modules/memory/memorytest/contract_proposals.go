// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// proposalsWaiting: the proposals of the channels asked for that are in
// no effect, oldest first, behind a key and cut at the limit.
func proposalsWaiting(t *testing.T, s memory.Store) {
	ctx := t.Context()
	general, random, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first, second := newEntry(general, day), newEntry(random, day.Add(time.Hour))
	acting := newEntry(general, day.Add(2*time.Hour))
	acting.Acting = true
	elsewhere := newEntry(other, day)
	for _, e := range []memory.Entry{first, second, acting, confirmed(newEntry(general, day)), elsewhere} {
		if err := s.InsertEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	channels := []uuid.UUID{general, random}
	got, err := s.ProposalsIn(ctx, channels, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Fatalf("waiting: %+v, %v", got, err)
	}
	page, err := s.ProposalsIn(ctx, channels, time.Time{}, uuid.UUID{}, 1)
	if err != nil || len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("a page of one: %+v, %v", page, err)
	}
	rest, err := s.ProposalsIn(ctx, channels, first.CreatedAt, first.ID, 10)
	if err != nil || len(rest) != 1 || rest[0].ID != second.ID {
		t.Errorf("behind the first: %+v, %v", rest, err)
	}
}
