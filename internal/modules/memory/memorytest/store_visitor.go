// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// DeleteVisitorEntries implements memory.Store.
func (s *Store) DeleteVisitorEntries(_ context.Context, visitorID uuid.UUID, messages, channels []uuid.UUID) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		return e.ProposedBy == visitorID || e.RequestedBy == visitorID ||
			e.MessageID != (uuid.UUID{}) && slices.Contains(messages, e.MessageID) || slices.Contains(channels, e.ChannelID)
	})
	for _, e := range out {
		delete(s.data().entries, e.ID)
	}
	return out, nil
}
