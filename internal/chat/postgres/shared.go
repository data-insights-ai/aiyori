// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// SharedChannels implements chat.Store.
func (s *Store) SharedChannels(ctx context.Context, userID, otherID uuid.UUID, reach []uuid.UUID, after uuid.UUID, limit int) ([]chat.Channel, error) {
	rows, err := s.q(ctx).SharedChannels(ctx, gen.SharedChannelsParams{
		UserID: userID, OtherID: otherID, Reach: reach, After: after, RowLimit: safecast.IntToInt32(min(limit, 1000)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]chat.Channel, len(rows))
	for i, r := range rows {
		out[i] = schema.Channel(r)
	}
	return out, nil
}
