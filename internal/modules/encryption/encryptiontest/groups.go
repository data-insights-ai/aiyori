// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

type groupStore struct{ *Store }

func (g groupStore) InTx(ctx context.Context, fn func(context.Context, mlsgroups.Store) error) error {
	return g.tx(func(s *Store) error { return fn(ctx, groupStore{s}) })
}

func (g groupStore) Group(_ context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	defer g.lock()()
	gr, ok := g.data().groups[channelID]
	if !ok {
		return mlsgroups.Group{}, encryption.ErrNotFound
	}
	return gr, nil
}

func (g groupStore) GroupForUpdate(ctx context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	return g.Group(ctx, channelID)
}

func (g groupStore) GroupForShare(ctx context.Context, channelID uuid.UUID) (mlsgroups.Group, error) {
	return g.Group(ctx, channelID)
}

func (g groupStore) InsertGroup(_ context.Context, gr mlsgroups.Group) error {
	defer g.lock()()
	if _, ok := g.data().groups[gr.ChannelID]; ok {
		return encryption.ErrConflict
	}
	g.data().groups[gr.ChannelID] = gr
	return nil
}

// SetGroup implements mlsgroups.Store: a channel with no group keeps none.
func (g groupStore) SetGroup(_ context.Context, gr mlsgroups.Group) error {
	defer g.lock()()
	if _, ok := g.data().groups[gr.ChannelID]; ok {
		g.data().groups[gr.ChannelID] = gr
	}
	return nil
}

// refers is errNoRow unless the channel has a group and the devices are
// stored, as a row's foreign keys ask; under the lock.
func (g groupStore) refers(channelID uuid.UUID, deviceIDs ...uuid.UUID) error {
	if _, ok := g.data().groups[channelID]; !ok {
		return errNoRow
	}
	for _, id := range deviceIDs {
		if _, ok := g.data().devices[id]; !ok {
			return errNoRow
		}
	}
	return nil
}

// Seats implements mlsgroups.Store, by device.
func (g groupStore) Seats(_ context.Context, channelID uuid.UUID) ([]mlsgroups.Seat, error) {
	defer g.lock()()
	var out []mlsgroups.Seat
	for _, id := range g.data().seats[channelID] {
		dev := g.data().devices[id]
		out = append(out, mlsgroups.Seat{DeviceID: id, UserID: dev.UserID, Revoked: dev.RevokedAt != nil})
	}
	slices.SortFunc(out, func(a, b mlsgroups.Seat) int { return a.DeviceID.Compare(b.DeviceID) })
	return out, nil
}

// AddSeats implements mlsgroups.Store: ErrConflict for a device seated
// already, as the seat's key refuses it.
func (g groupStore) AddSeats(_ context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error {
	defer g.lock()()
	if err := g.refers(channelID, deviceIDs...); err != nil {
		return err
	}
	seats := slices.Clone(g.data().seats[channelID])
	for _, id := range deviceIDs {
		if slices.Contains(seats, id) {
			return encryption.ErrConflict
		}
		seats = append(seats, id)
	}
	g.data().seats[channelID] = seats
	return nil
}

func (g groupStore) RemoveSeats(_ context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error {
	defer g.lock()()
	g.data().seats[channelID] = slices.DeleteFunc(g.data().seats[channelID], func(id uuid.UUID) bool { return slices.Contains(deviceIDs, id) })
	return nil
}

func (g groupStore) InsertCommit(_ context.Context, c mlsgroups.Commit) error {
	defer g.lock()()
	if err := g.refers(c.ChannelID, c.DeviceID); err != nil {
		return err
	}
	if slices.ContainsFunc(g.data().commits, func(o mlsgroups.Commit) bool {
		return o.ChannelID == c.ChannelID && o.Generation == c.Generation && o.Epoch == c.Epoch
	}) {
		return encryption.ErrConflict
	}
	g.data().commits = append(g.data().commits, c)
	return nil
}

// CommitsSince implements mlsgroups.Store: by epoch, a page at most
// MaxCommitPage and MaxCommitPageBytes, but always the first.
func (g groupStore) CommitsSince(_ context.Context, channelID uuid.UUID, generation int32, epoch int64, limit int) ([]mlsgroups.Commit, error) {
	defer g.lock()()
	out, size := g.commitsFrom(channelID, generation, epoch), 0
	out = out[:min(limit, mlsgroups.MaxCommitPage, len(out))]
	for i, c := range out {
		size += len(c.Data) + len(c.GroupInfo)
		if i > 0 && size > mlsgroups.MaxCommitPageBytes {
			return out[:i], nil
		}
	}
	return out, nil
}

// CommitChanges implements mlsgroups.Store.
func (g groupStore) CommitChanges(_ context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]mlsgroups.Commit, error) {
	defer g.lock()()
	out := g.commitsFrom(channelID, generation, epoch)
	for i := range out {
		out[i].Data, out[i].GroupInfo = nil, nil
	}
	return out, nil
}

// commitsFrom are copies of the generation's commits made from epoch on,
// by epoch. The caller holds the lock.
func (g groupStore) commitsFrom(channelID uuid.UUID, generation int32, epoch int64) []mlsgroups.Commit {
	var out []mlsgroups.Commit
	for _, c := range g.data().commits {
		if c.ChannelID == channelID && c.Generation == generation && c.Epoch >= epoch {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b mlsgroups.Commit) int { return cmp.Compare(a.Epoch, b.Epoch) })
	return out
}

// InsertWelcome implements mlsgroups.Store: into a group, for a device
// stored, as the welcome's foreign keys ask.
func (g groupStore) InsertWelcome(_ context.Context, w mlsgroups.Welcome) error {
	defer g.lock()()
	if err := g.refers(w.ChannelID, w.DeviceID); err != nil {
		return err
	}
	g.data().welcomes = append(g.data().welcomes, w)
	return nil
}

// WelcomesOf implements mlsgroups.Store, by id.
func (g groupStore) WelcomesOf(_ context.Context, deviceID uuid.UUID) ([]mlsgroups.Welcome, error) {
	defer g.lock()()
	var out []mlsgroups.Welcome
	for _, w := range g.data().welcomes {
		if w.DeviceID == deviceID {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b mlsgroups.Welcome) int { return a.ID.Compare(b.ID) })
	return out, nil
}

func (g groupStore) DeleteWelcome(_ context.Context, deviceID, id uuid.UUID) error {
	defer g.lock()()
	before := len(g.data().welcomes)
	g.data().welcomes = slices.DeleteFunc(g.data().welcomes, func(w mlsgroups.Welcome) bool { return w.ID == id && w.DeviceID == deviceID })
	if len(g.data().welcomes) == before {
		return encryption.ErrNotFound
	}
	return nil
}

func (g groupStore) DeleteCommitsFrom(_ context.Context, channelID uuid.UUID, generation int32, epoch int64) error {
	defer g.lock()()
	g.data().commits = slices.DeleteFunc(g.data().commits, func(c mlsgroups.Commit) bool {
		return c.ChannelID == channelID && c.Generation == generation && c.Epoch >= epoch
	})
	return nil
}

func (g groupStore) DeleteCommitsBefore(_ context.Context, channelID uuid.UUID, generation int32) error {
	defer g.lock()()
	g.data().commits = slices.DeleteFunc(g.data().commits, func(c mlsgroups.Commit) bool { return c.ChannelID == channelID && c.Generation < generation })
	return nil
}

func (g groupStore) DeleteWelcomesAfter(_ context.Context, channelID uuid.UUID, epoch int64) error {
	defer g.lock()()
	g.data().welcomes = slices.DeleteFunc(g.data().welcomes, func(w mlsgroups.Welcome) bool { return w.ChannelID == channelID && w.Epoch > epoch })
	return nil
}

// InsertSkip implements mlsgroups.Store: in a group, of devices stored.
func (g groupStore) InsertSkip(_ context.Context, s mlsgroups.Skip) error {
	defer g.lock()()
	if err := g.refers(s.ChannelID, s.DeviceID, s.ReportedByDevice); err != nil {
		return err
	}
	g.data().skips = append(g.data().skips, s)
	return nil
}

// Skips implements mlsgroups.Store: newest first, then by id, at most
// MaxSkipsListed.
func (g groupStore) Skips(_ context.Context, channelID uuid.UUID, generation int32, limit int) ([]mlsgroups.Skip, error) {
	defer g.lock()()
	var out []mlsgroups.Skip
	for _, s := range g.data().skips {
		if s.ChannelID == channelID && s.Generation == generation {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b mlsgroups.Skip) int { return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), b.ID.Compare(a.ID)) })
	return out[:min(limit, mlsgroups.MaxSkipsListed, len(out))], nil
}

func (g groupStore) CountSkipsOf(_ context.Context, channelID, userID uuid.UUID, since time.Time) (int, error) {
	defer g.lock()()
	n := 0
	for _, s := range g.data().skips {
		if s.ChannelID == channelID && s.UserID == userID && !s.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

// InsertReport implements mlsgroups.Store: in a group, of devices stored.
func (g groupStore) InsertReport(_ context.Context, r mlsgroups.Report) error {
	defer g.lock()()
	if err := g.refers(r.ChannelID, r.DeviceID, r.ReportedByDevice); err != nil {
		return err
	}
	if !slices.ContainsFunc(g.data().reports, func(o mlsgroups.Report) bool {
		return o.ChannelID == r.ChannelID && o.Generation == r.Generation && o.Epoch == r.Epoch && o.ReportedBy == r.ReportedBy
	}) {
		g.data().reports = append(g.data().reports, r)
	}
	return nil
}

func (g groupStore) Reporters(_ context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]uuid.UUID, error) {
	defer g.lock()()
	var out []uuid.UUID
	for _, r := range g.data().reports {
		if r.ChannelID == channelID && r.Generation == generation && r.Epoch == epoch {
			out = append(out, r.ReportedBy)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

func (g groupStore) DeleteReportsFrom(_ context.Context, channelID uuid.UUID, generation int32, epoch int64) error {
	defer g.lock()()
	g.data().reports = slices.DeleteFunc(g.data().reports, func(r mlsgroups.Report) bool {
		return r.ChannelID == channelID && r.Generation == generation && r.Epoch >= epoch
	})
	return nil
}

func (g groupStore) HasReports(_ context.Context, channelID uuid.UUID, generation int32) (bool, error) {
	defer g.lock()()
	return slices.ContainsFunc(g.data().reports, func(r mlsgroups.Report) bool { return r.ChannelID == channelID && r.Generation == generation }), nil
}
