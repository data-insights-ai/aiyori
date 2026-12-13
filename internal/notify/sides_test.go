// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// sized counts a side of n people, as a store does: no further than most.
func sized(n int) notify.Counter {
	return func(_ context.Context, most int) (int, error) { return min(n, most), nil }
}

// The smaller side is taken while one is under a probe; when both pass
// the last, which is smaller is unknown, so the members are read: a
// conversation of 5,000 costs its 5,000, not the 30,000 who hold the
// setting.
func TestTheSmallerSideIsReadAndMembersWhenBothAreLarge(t *testing.T) {
	for _, c := range []struct {
		members, holders int
		want             notify.Side
	}{
		{0, 10, notify.SideNone},
		{10, 0, notify.SideNone},
		{2, 70, notify.SideMembers},
		{2, 1, notify.SideHolders},
		{5000, 3, notify.SideHolders},
		{100, 100, notify.SideMembers},
		{100, 5000, notify.SideMembers},
		{5000, 4000, notify.SideHolders},
		{5000, 30000, notify.SideMembers},
		{30000, 5000, notify.SideMembers},
	} {
		if got, err := notify.SmallerSide(t.Context(), sized(c.members), sized(c.holders)); err != nil || got != c.want {
			t.Errorf("%d members, %d holders: side %d, %v, want %d", c.members, c.holders, got, err, c.want)
		}
	}
}
