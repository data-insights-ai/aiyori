// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// Bounds of reported and skipped commits.
const (
	// MaxSkips is how many of a member's commits in a channel may be
	// skipped within SkipWindow before the member may not commit there
	// (ErrRateLimited) until the oldest of them is older.
	MaxSkips = 5
	// SkipWindow is the time MaxSkips and MaxReportsOfPoster count in.
	SkipWindow = time.Hour
	// MaxReportsOfPoster is how often a member reports one poster's
	// commits in a channel within SkipWindow (the Reports limiter), so no
	// one keeps a member's commits in question.
	MaxReportsOfPoster = 5
	// MinReporters is the fewest members other than the poster whose
	// reports skip a commit; more than half of those with a device in the
	// group must report it too.
	MinReporters = 2
	// MaxSkipsListed is how many skips of the generation the roster lists.
	MaxSkipsListed = 50
)

// throttled refuses a member whose commits in the channel were skipped
// MaxSkips times within SkipWindow: what they post no browser applies.
func (s *Service) throttled(ctx context.Context, channelID, userID uuid.UUID) error {
	n, err := s.store.CountSkipsOf(ctx, channelID, userID, s.now().Add(-SkipWindow))
	if err != nil {
		return err
	}
	if n >= MaxSkips {
		return fmt.Errorf("%w: %d of your commits were skipped within %s", encryption.ErrRateLimited, n, SkipWindow)
	}
	return nil
}

// Skip reports the commit made from epoch, which the caller's browser
// could not apply. Every browser checks a commit the same way, so a
// commit one cannot apply none applies; but one member's word is not
// enough: the commit is skipped only once at least MinReporters members
// other than its poster reported it, and more than half of those with a
// device in the group. Then it and every commit after it are taken out:
// the group goes back to epoch, with that epoch's GroupInfo and seats,
// the welcomes and reports of those commits are gone, the skip is
// recorded with the poster and audited with the reporters, and the next
// commit made from epoch is taken. Until then the report is kept and the
// group answered as it is. A commit that removed devices, or is followed
// by one that did, is never skipped (ErrForbidden): rolling it back would
// let removed devices read again. The caller is a member reporting from a
// device of theirs in the group; ErrConflict when no commit of the
// generation was made from epoch.
func (s *Service) Skip(ctx context.Context, channelID uuid.UUID, epoch int64, deviceID uuid.UUID) (Group, error) {
	p, _, err := encryption.Member(ctx, s.chats, channelID)
	if err != nil {
		return Group{}, err
	}
	if _, err := s.devices.Own(ctx, deviceID); err != nil {
		return Group{}, err
	}
	if err := allow(ctx, s.limits.Skips, p.UserID.String(), "reports"); err != nil {
		return Group{}, err
	}
	poster, err := s.posterOf(ctx, channelID, epoch)
	if err != nil {
		return Group{}, err
	}
	if err := allow(ctx, s.limits.Reports, p.UserID.String()+":"+channelID.String()+":"+poster.String(), "reports of this member's commits"); err != nil {
		return Group{}, err
	}
	report := Report{ChannelID: channelID, Epoch: epoch, UserID: poster, ReportedBy: p.UserID, ReportedByDevice: deviceID}
	var out Group
	var reporters []uuid.UUID
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		out, reporters, err = s.report(ctx, tx, report)
		return err
	})
	if err != nil || reporters == nil {
		return out, err
	}
	encryption.Record(ctx, s.audit, p, audit.EncryptionCommitSkipped, "channels/"+channelID.String(), map[string]string{
		"generation": strconv.Itoa(int(out.Generation)), "epoch": strconv.FormatInt(epoch, 10), "user": poster.String(),
		"reporters": strings.Join(ids(reporters), ","),
	})
	return out, nil
}

func ids(list []uuid.UUID) []string {
	out := make([]string, len(list))
	for i, id := range list {
		out[i] = id.String()
	}
	return out
}

// posterOf is who posted the current generation's commit made from
// epoch; ErrConflict when there is none.
func (s *Service) posterOf(ctx context.Context, channelID uuid.UUID, epoch int64) (uuid.UUID, error) {
	g, err := s.store.Group(ctx, channelID)
	if err != nil {
		return uuid.UUID{}, err
	}
	var list []Commit
	if epoch >= 0 {
		list, err = s.store.CommitsSince(ctx, channelID, g.Generation, epoch, 1)
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if len(list) == 0 || list[0].Epoch != epoch {
		return uuid.UUID{}, fmt.Errorf("%w: epoch: no commit was made from %d", encryption.ErrConflict, epoch)
	}
	return list[0].UserID, nil
}

// report keeps r and, once the reporters make a quorum, skips the commit;
// it answers the group and, when it skipped, the reporters.
func (s *Service) report(ctx context.Context, tx Store, r Report) (Group, []uuid.UUID, error) {
	g, err := tx.GroupForUpdate(ctx, r.ChannelID)
	if err != nil {
		return Group{}, nil, err
	}
	if err := seated(ctx, tx, r.ChannelID, r.ReportedByDevice); err != nil {
		return Group{}, nil, err
	}
	taken, err := commitsFrom(ctx, tx, g, r.Epoch)
	if err != nil {
		return Group{}, nil, err
	}
	if r.Epoch >= g.Epoch || len(taken) == 0 || taken[0].Epoch != r.Epoch || taken[0].UserID != r.UserID {
		return Group{}, nil, fmt.Errorf("%w: epoch: no commit was made from %d; the group is at %d", encryption.ErrConflict, r.Epoch, g.Epoch)
	}
	if slices.ContainsFunc(taken, func(c Commit) bool { return len(c.Removed) > 0 }) {
		return Group{}, nil, fmt.Errorf("%w: epoch: the commit or a later one removed devices; start the channel's next group instead", encryption.ErrForbidden)
	}
	r.Generation, r.DeviceID, r.CreatedAt = g.Generation, taken[0].DeviceID, s.now()
	if err := tx.InsertReport(ctx, r); err != nil {
		return Group{}, nil, err
	}
	reporters, err := quorum(ctx, tx, g, r)
	if err != nil || reporters == nil {
		return g, nil, err
	}
	back, err := s.rollBack(ctx, tx, g, taken)
	if err != nil {
		return Group{}, nil, err
	}
	skip := Skip{
		ID: uuid.NewV7(), ChannelID: r.ChannelID, Generation: g.Generation, Epoch: r.Epoch, UserID: r.UserID, DeviceID: r.DeviceID,
		ReportedBy: r.ReportedBy, ReportedByDevice: r.ReportedByDevice, CreatedAt: back.UpdatedAt,
	}
	if err := tx.InsertSkip(ctx, skip); err != nil {
		return Group{}, nil, err
	}
	return back, reporters, tx.Emit(ctx, encryption.Event{Type: encryption.GroupCommitted, ChannelID: r.ChannelID})
}

// quorum are the members other than the poster with a device in the group
// who reported the commit, when they are at least MinReporters and more
// than half of those members; nil otherwise.
func quorum(ctx context.Context, tx Store, g Group, r Report) ([]uuid.UUID, error) {
	reported, err := tx.Reporters(ctx, g.ChannelID, g.Generation, r.Epoch)
	if err != nil {
		return nil, err
	}
	seats, err := tx.Seats(ctx, g.ChannelID)
	if err != nil {
		return nil, err
	}
	others := map[uuid.UUID]bool{}
	for _, seat := range seats {
		if !seat.Revoked && seat.UserID != r.UserID {
			others[seat.UserID] = true
		}
	}
	reporters := slices.DeleteFunc(reported, func(id uuid.UUID) bool { return !others[id] })
	if len(reporters) < MinReporters || 2*len(reporters) <= len(others) {
		return nil, nil
	}
	return reporters, nil
}

// seated refuses a device that is not in the channel's group.
func seated(ctx context.Context, tx Store, channelID, deviceID uuid.UUID) error {
	seats, err := tx.Seats(ctx, channelID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(seats, func(s Seat) bool { return s.DeviceID == deviceID }) {
		return fmt.Errorf("%w: deviceId: a device of yours in the group", encryption.ErrForbidden)
	}
	return nil
}

// commitsFrom are all the group's commits of its generation made from
// epoch on, in order.
func commitsFrom(ctx context.Context, tx Store, g Group, epoch int64) ([]Commit, error) {
	var out []Commit
	for {
		page, err := tx.CommitsSince(ctx, g.ChannelID, g.Generation, epoch, MaxCommitPage)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < MaxCommitPage {
			return out, nil
		}
		epoch = page[len(page)-1].Epoch + 1
	}
}

// rollBack takes the commits out, the oldest first in taken, none of which
// removed a device: the devices they added unseated, their welcomes,
// reports and themselves deleted, and the group back at the first one's
// epoch with that epoch's GroupInfo.
func (s *Service) rollBack(ctx context.Context, tx Store, g Group, taken []Commit) (Group, error) {
	epoch := taken[0].Epoch
	back := g
	back.Epoch, back.GroupInfo, back.UpdatedAt = epoch, g.InitialGroupInfo, s.now()
	if epoch > 0 {
		prev, err := tx.CommitsSince(ctx, g.ChannelID, g.Generation, epoch-1, 1)
		if err != nil {
			return Group{}, err
		}
		if len(prev) == 0 || prev[0].Epoch != epoch-1 {
			return Group{}, fmt.Errorf("encryption/groups: no commit from epoch %d of the group at %d", epoch-1, g.Epoch)
		}
		back.GroupInfo = prev[0].GroupInfo
	}
	for _, c := range taken {
		if err := tx.RemoveSeats(ctx, g.ChannelID, c.Added); err != nil {
			return Group{}, err
		}
	}
	steps := []func() error{
		func() error { return tx.DeleteReportsFrom(ctx, g.ChannelID, g.Generation, epoch) },
		func() error { return tx.DeleteWelcomesAfter(ctx, g.ChannelID, epoch) },
		func() error { return tx.DeleteCommitsFrom(ctx, g.ChannelID, g.Generation, epoch) },
		func() error { return tx.SetGroup(ctx, back) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return Group{}, err
		}
	}
	return back, nil
}
