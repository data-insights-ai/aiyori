// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// stale is chat's refusal of a message out of epoch: a group that does
// not exist yet admits nothing either.
func stale(err error) error {
	if err == nil || errors.Is(err, encryption.ErrNotFound) {
		return chat.ErrStaleEpoch
	}
	return err
}

// Create starts the channel's group at epoch 0 with one device of the
// caller, a member: the browser made the group and its GroupInfo.
func (s *Service) Create(ctx context.Context, channelID, deviceID uuid.UUID, groupInfo []byte) (Group, error) {
	if _, _, err := encryption.Member(ctx, s.chats, channelID); err != nil {
		return Group{}, err
	}
	if _, err := s.devices.Own(ctx, deviceID); err != nil {
		return Group{}, err
	}
	if err := encryption.Bytes("groupInfo", groupInfo, MaxMessage); err != nil {
		return Group{}, err
	}
	if !starts(groupInfo, GroupID(channelID, 0)) {
		return Group{}, fmt.Errorf("%w: groupInfo: the GroupInfo of this channel's new group at epoch 0", encryption.ErrInvalidInput)
	}
	now := s.now()
	g := Group{ChannelID: channelID, GroupInfo: groupInfo, InitialGroupInfo: groupInfo, StartedAt: now, UpdatedAt: now}
	return g, s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.InsertGroup(ctx, g); err != nil {
			return err
		}
		if err := tx.AddSeats(ctx, channelID, []uuid.UUID{deviceID}); err != nil {
			return err
		}
		return tx.Emit(ctx, encryption.Event{Type: encryption.GroupCommitted, ChannelID: channelID})
	})
}

// NewCommit is a commit as the browser hands it over: made by DeviceID
// from Epoch, with the GroupInfo of the epoch it leads to, the devices
// it adds and removes and, when it adds any, their welcome. An external
// commit is the committing device joining by itself (resync: replacing
// its owner's devices named in Removed).
type NewCommit struct {
	DeviceID  uuid.UUID
	Epoch     int64
	Commit    []byte
	GroupInfo []byte
	Welcome   []byte
	Added     []uuid.UUID
	Removed   []uuid.UUID
	External  bool
}

// Commit orders a commit: only one made from the current epoch wins, and
// the next one must be made from the epoch it leads to (ErrConflict
// otherwise; the browser fetches the winner, processes it and commits
// again). Only members commit, from a device of theirs in the group, or
// joining it by external commit, and not after MaxSkips of their commits
// were skipped within SkipWindow (ErrRateLimited). A device joins only as
// itself, with its registered key. A commit adds only
// active devices of the channel's members that are not in the group, and
// removes only strays and the committer's own devices.
func (s *Service) Commit(ctx context.Context, channelID uuid.UUID, in NewCommit) (Group, error) {
	p, _, err := encryption.Member(ctx, s.chats, channelID)
	if err != nil {
		return Group{}, err
	}
	d, err := s.devices.Own(ctx, in.DeviceID)
	if err != nil {
		return Group{}, err
	}
	if err := in.check(); err != nil {
		return Group{}, err
	}
	if err := s.throttled(ctx, channelID, p.UserID); err != nil {
		return Group{}, err
	}
	members, err := s.chats.MemberIDs(ctx, channelID)
	if err != nil {
		return Group{}, err
	}
	addable, err := s.addable(ctx, in.Added, members)
	if err != nil {
		return Group{}, err
	}
	var next Group
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		g, err := tx.GroupForUpdate(ctx, channelID)
		if err != nil {
			return err
		}
		if g.Epoch != in.Epoch {
			return fmt.Errorf("%w: epoch: the group is at %d", encryption.ErrConflict, g.Epoch)
		}
		if err := in.framed(GroupID(channelID, g.Generation), d); err != nil {
			return err
		}
		seats, err := tx.Seats(ctx, channelID)
		if err != nil {
			return err
		}
		if err := in.fits(seats, members, p.UserID); err != nil {
			return err
		}
		if in.External && slices.ContainsFunc(seats, func(s Seat) bool { return s.DeviceID == in.DeviceID }) {
			// A device in the group that rejoins (another member removed
			// it, or it lost its state) keeps its seat.
			in.Added = nil
		}
		next = g
		next.Epoch, next.GroupInfo, next.UpdatedAt = g.Epoch+1, in.GroupInfo, s.now()
		return s.apply(ctx, tx, in, p.UserID, next, addable)
	})
	return next, err
}

// check bounds the commit's parts.
func (in NewCommit) check() error {
	if in.Epoch < 0 {
		return fmt.Errorf("%w: epoch: 0 or more", encryption.ErrInvalidInput)
	}
	errs := []error{encryption.Bytes("commit", in.Commit, MaxMessage), encryption.Bytes("groupInfo", in.GroupInfo, MaxMessage)}
	adds := len(in.Added) > 0 && !in.External
	switch {
	case adds:
		errs = append(errs, encryption.Bytes("welcome", in.Welcome, MaxMessage))
	case in.Welcome != nil:
		errs = append(errs, fmt.Errorf("%w: welcome: only with added devices", encryption.ErrInvalidInput))
	}
	if in.External && !slices.Equal(in.Added, []uuid.UUID{in.DeviceID}) {
		errs = append(errs, fmt.Errorf("%w: added: an external commit adds exactly the committing device", encryption.ErrInvalidInput))
	}
	if twice(in.Added) || twice(in.Removed) {
		errs = append(errs, fmt.Errorf("%w: added and removed: each device once", encryption.ErrInvalidInput))
	}
	return errors.Join(errs...)
}

func twice(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return true
		}
		seen[id] = true
	}
	return false
}

// addable checks that every added device is active and its owner a
// member of the channel.
func (s *Service) addable(ctx context.Context, added, members []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	owners := map[uuid.UUID]uuid.UUID{}
	for _, id := range added {
		d, err := s.devices.Device(ctx, id)
		if errors.Is(err, encryption.ErrNotFound) || err == nil && (d.RevokedAt != nil || !slices.Contains(members, d.UserID)) {
			return nil, fmt.Errorf("%w: added: %s is no active device of a member", encryption.ErrInvalidInput, id)
		}
		if err != nil {
			return nil, err
		}
		owners[id] = d.UserID
	}
	return owners, nil
}

// fits checks the commit against the group's seats: the committer sits
// in it unless it joins by external commit, which a seated device may do
// to rejoin and a new device only when its owner has a device in the
// group (a person comes in only by a member's add, on the member's
// explicit action, docs/adr/0006); added devices do not sit in it, and
// every removed device is a stray or the caller's own.
func (in NewCommit) fits(seats []Seat, members []uuid.UUID, caller uuid.UUID) error {
	seated := func(id uuid.UUID) (Seat, bool) {
		i := slices.IndexFunc(seats, func(s Seat) bool { return s.DeviceID == id })
		if i < 0 {
			return Seat{}, false
		}
		return seats[i], true
	}
	_, sits := seated(in.DeviceID)
	if !sits && !in.External {
		return fmt.Errorf("%w: deviceId: a commit comes from a device in the group, or joins it by external commit", encryption.ErrForbidden)
	}
	if !sits && !slices.ContainsFunc(seats, func(s Seat) bool { return s.UserID == caller && !s.Revoked }) {
		return fmt.Errorf("%w: external: only a device of someone in the group joins by itself; a member adds a new person", encryption.ErrForbidden)
	}
	for _, id := range in.Added {
		if _, ok := seated(id); ok && !in.External {
			return fmt.Errorf("%w: added: %s is in the group", encryption.ErrConflict, id)
		}
	}
	stray := strays(seats, members)
	for _, id := range in.Removed {
		seat, ok := seated(id)
		switch {
		case !ok:
			return fmt.Errorf("%w: removed: %s is not in the group", encryption.ErrConflict, id)
		case id == in.DeviceID:
			return fmt.Errorf("%w: removed: a device does not remove itself", encryption.ErrInvalidInput)
		case seat.UserID != caller && !slices.Contains(stray, id):
			return fmt.Errorf("%w: removed: only devices of removed members, revoked devices and your own", encryption.ErrForbidden)
		}
	}
	return nil
}

// apply writes the commit, the new epoch, the seats and the welcomes, and
// tells the channel and each welcomed person.
func (s *Service) apply(ctx context.Context, tx Store, in NewCommit, committer uuid.UUID, next Group, owners map[uuid.UUID]uuid.UUID) error {
	c := Commit{
		ChannelID: next.ChannelID, Generation: next.Generation, Epoch: in.Epoch, UserID: committer, DeviceID: in.DeviceID, Data: in.Commit, GroupInfo: in.GroupInfo,
		Added: in.Added, Removed: in.Removed, External: in.External, CreatedAt: next.UpdatedAt,
	}
	steps := []func() error{
		func() error { return tx.InsertCommit(ctx, c) },
		func() error { return s.expire(ctx, tx, next) },
		func() error { return tx.SetGroup(ctx, next) },
		func() error { return tx.RemoveSeats(ctx, next.ChannelID, in.Removed) },
		func() error { return tx.AddSeats(ctx, next.ChannelID, in.Added) },
		func() error {
			return tx.Emit(ctx, encryption.Event{Type: encryption.GroupCommitted, ChannelID: next.ChannelID})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	if in.External {
		return nil
	}
	told := map[uuid.UUID]bool{}
	for _, id := range in.Added {
		w := Welcome{ID: uuid.NewV7(), ChannelID: next.ChannelID, DeviceID: id, Epoch: next.Epoch, Data: in.Welcome, CreatedAt: next.UpdatedAt}
		if err := tx.InsertWelcome(ctx, w); err != nil {
			return err
		}
		if owner := owners[id]; !told[owner] {
			told[owner] = true
			if err := tx.Emit(ctx, encryption.Event{Type: encryption.DeviceWelcomed, UserID: owner}); err != nil {
				return err
			}
		}
	}
	return nil
}

// expire deletes the commits of the generation a reset left once
// KeptGeneration passed since the reset.
func (s *Service) expire(ctx context.Context, tx Store, g Group) error {
	if g.Generation == 0 || s.now().Before(g.StartedAt.Add(KeptGeneration)) {
		return nil
	}
	return tx.DeleteCommitsBefore(ctx, g.ChannelID, g.Generation)
}
