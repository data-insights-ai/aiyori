// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres/gen"
)

type groupStore struct{ *Store }

var _ mlsgroups.Store = groupStore{}

func (g groupStore) InTx(ctx context.Context, fn func(context.Context, mlsgroups.Store) error) error {
	return g.inTx(ctx, func(ctx context.Context, s *Store) error { return fn(ctx, groupStore{s}) })
}

func toGroup(r gen.EncryptionGroup) mlsgroups.Group {
	return mlsgroups.Group{
		ChannelID: r.ChannelID, Generation: r.Generation, Epoch: r.Epoch, GroupInfo: r.GroupInfo, InitialGroupInfo: r.InitialGroupInfo,
		StartedBy: r.StartedBy, StartedAt: r.StartedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (g groupStore) Group(ctx context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	r, err := g.q(ctx).Group(ctx, channelID)
	return toGroup(r), mapErr(err)
}

func (g groupStore) GroupForUpdate(ctx context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	r, err := g.q(ctx).GroupForUpdate(ctx, channelID)
	return toGroup(r), mapErr(err)
}

func (g groupStore) GroupForShare(ctx context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	r, err := g.q(ctx).GroupForShare(ctx, channelID)
	return toGroup(r), mapErr(err)
}

func (g groupStore) InsertGroup(ctx context.Context, gr mlsgroups.Group) error {
	return mapErr(g.q(ctx).InsertGroup(ctx, gen.InsertGroupParams{
		ChannelID: gr.ChannelID, Generation: gr.Generation, Epoch: gr.Epoch, GroupInfo: gr.GroupInfo, InitialGroupInfo: gr.InitialGroupInfo,
		StartedBy: gr.StartedBy, StartedAt: gr.StartedAt, UpdatedAt: gr.UpdatedAt,
	}))
}

func (g groupStore) SetGroup(ctx context.Context, gr mlsgroups.Group) error {
	return g.q(ctx).SetGroup(ctx, gen.SetGroupParams{
		ChannelID: gr.ChannelID, Generation: gr.Generation, Epoch: gr.Epoch, GroupInfo: gr.GroupInfo, InitialGroupInfo: gr.InitialGroupInfo,
		StartedBy: gr.StartedBy, StartedAt: gr.StartedAt, UpdatedAt: gr.UpdatedAt,
	})
}

func (g groupStore) Seats(ctx context.Context, channelID uuid.UUID) ([]mlsgroups.Seat, error) {
	rows, err := g.q(ctx).Seats(ctx, channelID)
	if err != nil {
		return nil, err
	}
	out := make([]mlsgroups.Seat, len(rows))
	for i, r := range rows {
		out[i] = mlsgroups.Seat{DeviceID: r.DeviceID, UserID: r.UserID, Revoked: r.Revoked}
	}
	return out, nil
}

func (g groupStore) AddSeats(ctx context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error {
	for _, id := range deviceIDs {
		if err := mapErr(g.q(ctx).AddSeat(ctx, gen.AddSeatParams{ChannelID: channelID, DeviceID: id})); err != nil {
			return err
		}
	}
	return nil
}

func (g groupStore) RemoveSeats(ctx context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	return g.q(ctx).RemoveSeats(ctx, gen.RemoveSeatsParams{ChannelID: channelID, DeviceIds: deviceIDs})
}

func (g groupStore) InsertCommit(ctx context.Context, c mlsgroups.Commit) error {
	return mapErr(g.q(ctx).InsertCommit(ctx, gen.InsertCommitParams{
		ChannelID: c.ChannelID, Generation: c.Generation, Epoch: c.Epoch, UserID: c.UserID, DeviceID: c.DeviceID, Data: c.Data, GroupInfo: c.GroupInfo,
		// pgx writes a nil slice as NULL; the columns hold an empty array.
		Added: orEmpty(c.Added), Removed: orEmpty(c.Removed), External: c.External, CreatedAt: c.CreatedAt,
	}))
}

func (g groupStore) CommitsSince(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64, limit int) ([]mlsgroups.Commit, error) {
	rows, err := g.q(ctx).CommitsSince(ctx, gen.CommitsSinceParams{
		ChannelID: channelID, Generation: generation, Epoch: epoch,
		RowLimit: safecast.IntToInt32(min(limit, mlsgroups.MaxCommitPage)), MaxBytes: mlsgroups.MaxCommitPageBytes,
	})
	if err != nil {
		return nil, err
	}
	out := make([]mlsgroups.Commit, len(rows))
	for i, r := range rows {
		out[i] = mlsgroups.Commit{
			ChannelID: r.ChannelID, Generation: r.Generation, Epoch: r.Epoch, UserID: r.UserID, DeviceID: r.DeviceID, Data: r.Data, GroupInfo: r.GroupInfo,
			Added: r.Added, Removed: r.Removed, External: r.External, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

func (g groupStore) CommitChanges(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]mlsgroups.Commit, error) {
	rows, err := g.q(ctx).CommitChanges(ctx, gen.CommitChangesParams{ChannelID: channelID, Generation: generation, Epoch: epoch})
	if err != nil {
		return nil, err
	}
	out := make([]mlsgroups.Commit, len(rows))
	for i, r := range rows {
		out[i] = mlsgroups.Commit{
			ChannelID: channelID, Generation: generation, Epoch: r.Epoch, UserID: r.UserID, DeviceID: r.DeviceID,
			Added: r.Added, Removed: r.Removed, External: r.External, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

func (g groupStore) InsertWelcome(ctx context.Context, w mlsgroups.Welcome) error {
	return g.q(ctx).InsertWelcome(ctx, gen.InsertWelcomeParams{
		ID: w.ID, ChannelID: w.ChannelID, DeviceID: w.DeviceID, Epoch: w.Epoch, Data: w.Data, CreatedAt: w.CreatedAt,
	})
}

func (g groupStore) WelcomesOf(ctx context.Context, deviceID uuid.UUID) ([]mlsgroups.Welcome, error) {
	rows, err := g.q(ctx).WelcomesOf(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	out := make([]mlsgroups.Welcome, len(rows))
	for i, r := range rows {
		out[i] = mlsgroups.Welcome{ID: r.ID, ChannelID: r.ChannelID, DeviceID: r.DeviceID, Epoch: r.Epoch, Data: r.Data, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

func (g groupStore) DeleteWelcome(ctx context.Context, deviceID, id uuid.UUID) error {
	n, err := g.q(ctx).DeleteWelcome(ctx, gen.DeleteWelcomeParams{DeviceID: deviceID, ID: id})
	if err == nil && n == 0 {
		return encryption.ErrNotFound
	}
	return err
}

func orEmpty(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func (g groupStore) DeleteCommitsFrom(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) error {
	return g.q(ctx).DeleteCommitsFrom(ctx, gen.DeleteCommitsFromParams{ChannelID: channelID, Generation: generation, Epoch: epoch})
}

func (g groupStore) DeleteCommitsBefore(ctx context.Context, channelID uuid.UUID, generation int32) error {
	return g.q(ctx).DeleteCommitsBefore(ctx, gen.DeleteCommitsBeforeParams{ChannelID: channelID, Generation: generation})
}

func (g groupStore) DeleteWelcomesAfter(ctx context.Context, channelID uuid.UUID, epoch int64) error {
	return g.q(ctx).DeleteWelcomesAfter(ctx, gen.DeleteWelcomesAfterParams{ChannelID: channelID, Epoch: epoch})
}

func (g groupStore) InsertSkip(ctx context.Context, s mlsgroups.Skip) error {
	return g.q(ctx).InsertSkip(ctx, gen.InsertSkipParams{
		ID: s.ID, ChannelID: s.ChannelID, Generation: s.Generation, Epoch: s.Epoch, UserID: s.UserID, DeviceID: s.DeviceID,
		ReportedBy: s.ReportedBy, ReportedByDevice: s.ReportedByDevice, CreatedAt: s.CreatedAt,
	})
}

func (g groupStore) Skips(ctx context.Context, channelID uuid.UUID, generation int32, limit int) ([]mlsgroups.Skip, error) {
	limit = min(limit, mlsgroups.MaxSkipsListed)
	rows, err := g.q(ctx).Skips(ctx, gen.SkipsParams{ChannelID: channelID, Generation: generation, Limit: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]mlsgroups.Skip, len(rows))
	for i, r := range rows {
		out[i] = mlsgroups.Skip(r)
	}
	return out, nil
}

func (g groupStore) CountSkipsOf(ctx context.Context, channelID, userID uuid.UUID, since time.Time) (int, error) {
	n, err := g.q(ctx).CountSkipsOf(ctx, gen.CountSkipsOfParams{ChannelID: channelID, UserID: userID, CreatedAt: since})
	return int(n), err
}

func (g groupStore) InsertReport(ctx context.Context, r mlsgroups.Report) error {
	return g.q(ctx).InsertReport(ctx, gen.InsertReportParams(r))
}

func (g groupStore) Reporters(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]uuid.UUID, error) {
	return g.q(ctx).Reporters(ctx, gen.ReportersParams{ChannelID: channelID, Generation: generation, Epoch: epoch})
}

func (g groupStore) DeleteReportsFrom(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) error {
	return g.q(ctx).DeleteReportsFrom(ctx, gen.DeleteReportsFromParams{ChannelID: channelID, Generation: generation, Epoch: epoch})
}

func (g groupStore) HasReports(ctx context.Context, channelID uuid.UUID, generation int32) (bool, error) {
	return g.q(ctx).HasReports(ctx, gen.HasReportsParams{ChannelID: channelID, Generation: generation})
}
