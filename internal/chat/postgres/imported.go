// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// NewestImportedBefore implements chat.ImportedStore.
func (s *Store) NewestImportedBefore(ctx context.Context, channelID, before uuid.UUID) (uuid.UUID, bool, error) {
	return found(s.q(ctx).NewestImportedBefore(ctx, gen.NewestImportedBeforeParams{ChannelID: channelID, ID: before}))
}

// FirstNotImportedAfter implements chat.ImportedStore.
func (s *Store) FirstNotImportedAfter(ctx context.Context, channelID, after uuid.UUID) (uuid.UUID, bool, error) {
	return found(s.q(ctx).FirstNotImportedAfter(ctx, gen.FirstNotImportedAfterParams{ChannelID: channelID, ID: after}))
}

func found(id uuid.UUID, err error) (uuid.UUID, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, false, nil
	}
	return id, err == nil, err
}
