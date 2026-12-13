// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// DeleteVisitorEntries implements memory.Store.
func (s *Store) DeleteVisitorEntries(ctx context.Context, visitorID uuid.UUID, messages, channels []uuid.UUID) ([]memory.Entry, error) {
	rows, err := s.q(ctx).DeleteVisitorEntries(ctx, gen.DeleteVisitorEntriesParams{
		Visitor: visitorID, Messages: append([]uuid.UUID{}, messages...), Channels: append([]uuid.UUID{}, channels...),
	})
	return entriesOf(rows), err
}
