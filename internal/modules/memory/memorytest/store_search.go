// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// FindEntries implements memory.Store.
func (s *Store) FindEntries(_ context.Context, q search.TextQuery) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		found := search.MatchCount(e.Text, q.Words) > 0
		if q.Any {
			found = slices.ContainsFunc(q.Words, func(w string) bool { return search.MatchCount(e.Text, []string{w}) > 0 })
		}
		return found && e.InEffect() && slices.Contains(q.ChannelIDs, e.ChannelID) &&
			(q.Since.IsZero() || !e.UpdatedAt.Before(q.Since)) && (q.Until.IsZero() || e.UpdatedAt.Before(q.Until))
	})
	slices.Reverse(out)
	slices.SortStableFunc(out, func(a, b memory.Entry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out[:min(q.Limit, len(out))], nil
}
