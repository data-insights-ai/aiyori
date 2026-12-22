// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// keepUnconfirmed keeps, in a run's move, the versions whose calls now
// wait, and tells each person the first time theirs does.
func (s *Store) keepUnconfirmed(ctx context.Context, q *gen.Queries, list []workflows.Unconfirmed) error {
	for _, u := range list {
		n, err := q.InsertUnconfirmed(ctx, gen.InsertUnconfirmedParams{
			ID: u.ID, WorkflowID: u.WorkflowID, Version: version32(u.Version), PersonID: u.PersonID,
			ChannelID: nullable(u.ChannelID), AccountID: u.AccountID, CreatedAt: u.CreatedAt,
		})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := s.tellChanged(ctx, u.ID, []uuid.UUID{u.PersonID}); err != nil {
				return err
			}
		}
	}
	return nil
}

// dropUnconfirmed takes, with its confirmation, what a version's calls
// waited for, and tells each person.
func (s *Store) dropUnconfirmed(ctx context.Context, q *gen.Queries, workflowID uuid.UUID, version int) error {
	rows, err := q.DeleteUnconfirmed(ctx, gen.DeleteUnconfirmedParams{WorkflowID: workflowID, Version: version32(version)})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.tellChanged(ctx, r.ID, []uuid.UUID{r.PersonID}); err != nil {
			return err
		}
	}
	return nil
}

// UnconfirmedOf implements workflows.AskStore.
func (s *Store) UnconfirmedOf(
	ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Unconfirmed, error) {
	if afterAt.IsZero() {
		afterAt = time.Unix(0, 0)
	}
	rows, err := s.q(ctx).UnconfirmedOf(ctx, gen.UnconfirmedOfParams{
		PersonID: person, ChannelID: channelID, AfterAt: afterAt, AfterID: afterID, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]workflows.Unconfirmed, len(rows))
	for i, r := range rows {
		out[i] = unconfirmed(gen.UnconfirmedOneRow(r), person)
	}
	return out, err
}

// UnconfirmedOne implements workflows.AskStore.
func (s *Store) UnconfirmedOne(ctx context.Context, person, id uuid.UUID) (workflows.Unconfirmed, error) {
	row, err := s.q(ctx).UnconfirmedOne(ctx, gen.UnconfirmedOneParams{PersonID: person, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Unconfirmed{}, workflows.ErrNotFound
	}
	return unconfirmed(row, person), err
}

func unconfirmed(r gen.UnconfirmedOneRow, person uuid.UUID) workflows.Unconfirmed {
	return workflows.Unconfirmed{
		ID: r.ID, WorkflowID: r.WorkflowID, Version: int(r.Version), PersonID: person, ChannelID: orZero(r.ChannelID),
		AccountID: r.AccountID, CreatedAt: r.CreatedAt,
	}
}

// version32 is a version as the tables keep it.
func version32(v int) int32 { return safecast.IntToInt32(min(v, 1<<30)) }

// Reviewing implements workflows.AskStore.
func (s *Store) Reviewing(ctx context.Context, person uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]workflows.Review, error) {
	if afterAt.IsZero() {
		afterAt = time.Unix(0, 0)
	}
	rows, err := s.q(ctx).Reviewing(ctx, gen.ReviewingParams{
		PersonID: &person, AfterAt: afterAt, AfterID: afterID, RowLimit: safecast.IntToInt32(limit),
	})
	out := make([]workflows.Review, len(rows))
	for i, r := range rows {
		out[i] = workflows.Review{WorkflowID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
	}
	return out, err
}

// ReviewingOne implements workflows.AskStore.
func (s *Store) ReviewingOne(ctx context.Context, person, id uuid.UUID) (workflows.Review, error) {
	r, err := s.q(ctx).ReviewingOne(ctx, gen.ReviewingOneParams{PersonID: &person, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Review{}, workflows.ErrNotFound
	}
	return workflows.Review{WorkflowID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}, err
}
