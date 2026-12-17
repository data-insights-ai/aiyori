// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// ChannelLimits implements workflows.Store.
func (s *Store) ChannelLimits(ctx context.Context, channelID uuid.UUID) (workflows.ChannelLimits, error) {
	rows, err := s.q(ctx).ChannelLimits(ctx, channelID)
	if err != nil || len(rows) == 0 {
		return workflows.ChannelLimits{ChannelID: channelID}, err
	}
	r := rows[0]
	days := 0
	if r.RetentionDays.Valid {
		days = int(r.RetentionDays.Int32)
	}
	return workflows.ChannelLimits{
		ChannelID: r.ChannelID, Version: int(r.Version),
		Values: workflows.ChannelValues{
			WorkflowsPerChannel: own(r.WorkflowsPerChannel), RunsPerHour: own(r.RunsPerHour), RunsAtOnce: own(r.RunsAtOnce),
			FailuresBeforePause: own(r.FailuresBeforePause), RunDepth: own(r.RunDepth), StepsPerDefinition: own(r.StepsPerDefinition),
			BranchesPerParallel: own(r.BranchesPerParallel), MinIntervalMinutes: own(r.MinIntervalMinutes), DataPerRun: own(r.DataPerRun),
		},
		RetentionDays: days, UpdatedBy: orZero(r.UpdatedBy), UpdatedAt: r.UpdatedAt,
	}, nil
}

// SetChannelLimits implements workflows.Store: a channel's first limits
// are inserted only from version 0, later ones updated only from the
// version read, under the row's lock; ev goes in the same transaction.
func (s *Store) SetChannelLimits(ctx context.Context, l workflows.ChannelLimits, from int, ev workflows.Event) error {
	v := l.Values
	in := gen.InsertChannelLimitsParams{
		ChannelID: l.ChannelID, Version: safecast.IntToInt32(l.Version),
		WorkflowsPerChannel: stored(v.WorkflowsPerChannel), RunsPerHour: stored(v.RunsPerHour), RunsAtOnce: stored(v.RunsAtOnce),
		FailuresBeforePause: stored(v.FailuresBeforePause), RunDepth: stored(v.RunDepth), StepsPerDefinition: stored(v.StepsPerDefinition),
		BranchesPerParallel: stored(v.BranchesPerParallel), MinIntervalMinutes: stored(v.MinIntervalMinutes), DataPerRun: stored(v.DataPerRun),
		RetentionDays: pgtype.Int4{Int32: safecast.IntToInt32(l.RetentionDays), Valid: l.RetentionDays > 0},
		UpdatedBy:     nullable(l.UpdatedBy), UpdatedAt: l.UpdatedAt,
	}
	return s.inTx(ctx, func(q *gen.Queries) error {
		var n int64
		var err error
		if from == 0 {
			n, err = q.InsertChannelLimits(ctx, in)
		} else {
			n, err = q.UpdateChannelLimits(ctx, gen.UpdateChannelLimitsParams{
				Version: in.Version, WorkflowsPerChannel: in.WorkflowsPerChannel, RunsPerHour: in.RunsPerHour,
				RunsAtOnce: in.RunsAtOnce, FailuresBeforePause: in.FailuresBeforePause, RunDepth: in.RunDepth,
				StepsPerDefinition: in.StepsPerDefinition, BranchesPerParallel: in.BranchesPerParallel,
				MinIntervalMinutes: in.MinIntervalMinutes, DataPerRun: in.DataPerRun, RetentionDays: in.RetentionDays,
				UpdatedBy: in.UpdatedBy, UpdatedAt: in.UpdatedAt, ChannelID: in.ChannelID, FromVersion: safecast.IntToInt32(from),
			})
		}
		if err == nil && n == 0 {
			return workflows.ErrConflict
		}
		return err
	}, ev)
}

// ChannelRetentions implements workflows.Store.
func (s *Store) ChannelRetentions(ctx context.Context) (map[uuid.UUID]int, error) {
	rows, err := s.q(ctx).ChannelRetentions(ctx)
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.ChannelID] = int(r.RetentionDays)
	}
	return out, err
}

// own is a stored limit of a channel; nil follows the workspace's.
func own(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	return new(int(v.Int32))
}

// stored is a channel's limit as the row keeps it.
func stored(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: safecast.IntToInt32(*v), Valid: true}
}
