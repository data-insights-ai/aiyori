// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

// InsertKeylessAccount implements identity.Store.
func (s *Store) InsertKeylessAccount(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return s.q(ctx).InsertKeylessAccount(ctx, gen.InsertKeylessAccountParams{UserID: userID, CreatedAt: at})
}

// Keyless implements identity.Store.
func (s *Store) Keyless(ctx context.Context, userID uuid.UUID) (bool, error) {
	return s.q(ctx).KeylessAccount(ctx, userID)
}

// KeylessAmong implements serviceaccounts.Store.
func (s *Store) KeylessAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).KeylessAmong(ctx, ids)
}
