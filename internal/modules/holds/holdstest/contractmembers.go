// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

// MembersContract is what every members.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func MembersContract(t *testing.T, open func(t *testing.T) members.Store) {
	m := open(t)
	ctx := t.Context()
	held, other := uuid.NewV7(), uuid.NewV7()
	changes := []members.Change{
		{ID: "c", ChannelID: held, UserID: uuid.NewV7(), Added: false, At: now, By: uuid.NewV7()},
		{ID: "b", ChannelID: held, UserID: uuid.NewV7(), Added: true, At: now},
		{ID: "a", ChannelID: held, UserID: uuid.NewV7(), Added: true, At: now.Add(-time.Hour)},
		{ID: "d", ChannelID: other, UserID: uuid.NewV7(), Added: true, At: now},
	}
	for range 2 {
		if err := m.SaveChanges(ctx, changes); err != nil {
			t.Fatal(err)
		}
	}
	got, err := m.Changes(ctx, held)
	if err != nil || !sameChanges(got, changes[2], changes[1], changes[0]) {
		t.Errorf("held's, each once, oldest first, then by id: %+v, %v", got, err)
	}
	if got, err := m.Changes(ctx, uuid.NewV7()); err != nil || len(got) != 0 {
		t.Errorf("of none: %+v, %v", got, err)
	}
	if n, err := m.DropExcept(ctx, []uuid.UUID{held}); err != nil || n != 1 {
		t.Errorf("dropped all but held's: %d, %v", n, err)
	}
	if left, _ := m.Changes(ctx, other); len(left) != 0 {
		t.Errorf("a conversation no hold covers kept %+v", left)
	}
	if n, err := m.DropExcept(ctx, nil); err != nil || n != 3 {
		t.Errorf("no hold in force dropped %d, %v", n, err)
	}
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// sameChanges compares got with want by their times' instants.
func sameChanges(got []members.Change, want ...members.Change) bool {
	return slices.EqualFunc(got, want, func(a, b members.Change) bool {
		at := a.At.Equal(b.At)
		a.At, b.At = time.Time{}, time.Time{}
		return at && a == b
	})
}
