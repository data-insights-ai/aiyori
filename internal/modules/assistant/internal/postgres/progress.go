// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// KeepProgress implements progress.Store.
func (s *Store) KeepProgress(ctx context.Context, p progress.Kept) error {
	turns, err := json.Marshal(p.Turns)
	if err != nil {
		return fmt.Errorf("encode the turns: %w", err)
	}
	usage, err := json.Marshal(p.Usage)
	if err != nil {
		return fmt.Errorf("encode the usage: %w", err)
	}
	return s.q(ctx).KeepProgress(ctx, gen.KeepProgressParams{
		ReplyID: p.RunID, RequestedBy: p.RequestedBy, ConfirmationID: nullable(p.Confirmation),
		Turns: turns, Text: p.Text, Usage: usage, Began: p.Began, KeptAt: p.At,
	})
}

// Progress implements progress.Store.
func (s *Store) Progress(ctx context.Context, runID uuid.UUID) (progress.Kept, error) {
	row, err := s.q(ctx).Progress(ctx, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return progress.Kept{}, assistant.ErrNotFound
	}
	if err != nil {
		return progress.Kept{}, err
	}
	p := progress.Kept{
		RunID: row.ReplyID, RequestedBy: row.RequestedBy, Confirmation: maybe.Value(row.ConfirmationID),
		Text: row.Text, Began: row.Began, At: row.KeptAt,
	}
	if err := json.Unmarshal(row.Turns, &p.Turns); err != nil {
		return progress.Kept{}, fmt.Errorf("progress of %s: %w", runID, err)
	}
	if len(row.Usage) > 0 {
		if err := json.Unmarshal(row.Usage, &p.Usage); err != nil {
			return progress.Kept{}, fmt.Errorf("progress of %s: %w", runID, err)
		}
	}
	return p, nil
}

// DropProgress implements progress.Store.
func (s *Store) DropProgress(ctx context.Context, runID uuid.UUID) error {
	return s.q(ctx).DropProgress(ctx, runID)
}

// PruneProgress implements progress.Store.
func (s *Store) PruneProgress(ctx context.Context, before time.Time) error {
	return s.q(ctx).PruneProgress(ctx, before)
}
