// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// ProposalsIn implements memory.Store.
func (s *Store) ProposalsIn(_ context.Context, channels []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		behind := e.CreatedAt.After(afterAt) || e.CreatedAt.Equal(afterAt) && e.ID.Compare(afterID) > 0
		return slices.Contains(channels, e.ChannelID) && !e.InEffect() && behind
	})
	slices.SortStableFunc(out, func(a, b memory.Entry) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out[:min(limit, len(out))], nil
}
