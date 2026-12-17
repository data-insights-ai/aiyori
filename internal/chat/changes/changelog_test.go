// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
)

func TestChangesAfterResetsAtAnyGap(t *testing.T) {
	at := func(seqs ...int64) []changes.Change {
		out := make([]changes.Change, len(seqs))
		for i, s := range seqs {
			out[i] = changes.Change{Seq: s, Kind: chat.MessagePosted}
		}
		return out
	}
	for name, c := range map[string]struct {
		since, head int64
		items       []changes.Change
		reset       bool
		n           int
	}{
		"the next ones":            {48, 51, at(49, 50, 51), false, 3},
		"a page of them":           {48, 60, at(49, 50), false, 2},
		"at the head":              {51, 51, nil, false, 0},
		"past the head":            {52, 51, nil, true, 0},
		"the first one pruned":     {48, 51, at(50, 51), true, 0},
		"a hole in the middle":     {48, 51, at(49, 51), true, 0},
		"a hole before the last":   {40, 51, at(41, 42, 43, 45), true, 0},
		"everything after pruned":  {48, 51, nil, true, 0},
		"a conversation unchanged": {0, 0, nil, false, 0},
	} {
		got := changes.After(c.since, c.head, c.items)
		if got.Reset != c.reset || len(got.Items) != c.n || got.Seq != c.head {
			t.Errorf("%s: reset %v with %d changes at %d, want reset %v with %d at %d", name, got.Reset, len(got.Items), got.Seq, c.reset, c.n, c.head)
		}
	}
}
