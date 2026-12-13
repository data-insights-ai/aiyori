// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	"context"
	"fmt"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
)

// Reset starts the channel's next generation when its group cannot go on:
// a new MLS group, whose GroupInfo names GroupID of the next generation
// at epoch 0, with one device of the caller, a member, which sits in the
// current group (ErrForbidden otherwise), and only while a reported
// commit of the group stands (ErrConflict otherwise): a skip deletes its
// commit's reports, so a report left names a commit the group holds. The
// old generation's welcomes and seats go; its commits stay for
// KeptGeneration, until the next reset, for the members' browsers that
// were behind (Commits), and those of any older one go. Its skips stay,
// counted against their posters.
// A member whose commits are kept from the channel (throttled) resets
// nothing either, and resets are limited per member and channel and per
// channel (ErrRateLimited, "member-group-resets" and "group-resets"); a
// channel without a group is ErrNotFound, its first group is made by
// Create. It is audited.
func (s *Service) Reset(ctx context.Context, channelID, deviceID uuid.UUID, groupInfo []byte) (Group, error) {
	p, _, err := encryption.Member(ctx, s.chats, channelID)
	if err != nil {
		return Group{}, err
	}
	if _, err := s.devices.Own(ctx, deviceID); err != nil {
		return Group{}, err
	}
	g, err := s.mayReset(ctx, channelID, p.UserID, deviceID, groupInfo)
	if err != nil {
		return Group{}, err
	}
	now := s.now()
	next := Group{
		ChannelID: channelID, Generation: g.Generation + 1, GroupInfo: groupInfo, InitialGroupInfo: groupInfo,
		StartedBy: &p.UserID, StartedAt: now, UpdatedAt: now,
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		locked, err := tx.GroupForUpdate(ctx, channelID)
		if err != nil {
			return err
		}
		if locked.Generation != g.Generation {
			return fmt.Errorf("%w: generation: another member reset the group", encryption.ErrConflict)
		}
		if err := reported(ctx, tx, locked); err != nil {
			return err
		}
		if err := seated(ctx, tx, channelID, deviceID); err != nil {
			return err
		}
		return replace(ctx, tx, next, deviceID)
	})
	if err != nil {
		return Group{}, err
	}
	encryption.Record(ctx, s.audit, p, audit.EncryptionGroupReset, "channels/"+channelID.String(), map[string]string{
		"generation": strconv.Itoa(int(next.Generation)), "device": deviceID.String(),
	})
	return next, nil
}

// mayReset checks a reset of the channel's group by userID's device to
// the generation groupInfo starts, and counts it; it answers the group.
func (s *Service) mayReset(ctx context.Context, channelID, userID, deviceID uuid.UUID, groupInfo []byte) (Group, error) {
	if err := encryption.Bytes("groupInfo", groupInfo, MaxMessage); err != nil {
		return Group{}, err
	}
	g, err := s.store.Group(ctx, channelID)
	if err != nil {
		return Group{}, err
	}
	if !starts(groupInfo, GroupID(channelID, g.Generation+1)) {
		return Group{}, fmt.Errorf("%w: groupInfo: the GroupInfo of this channel's group of generation %d at epoch 0", encryption.ErrInvalidInput, g.Generation+1)
	}
	if err := seated(ctx, s.store, channelID, deviceID); err != nil {
		return Group{}, err
	}
	if err := s.throttled(ctx, channelID, userID); err != nil {
		return Group{}, err
	}
	if err := reported(ctx, s.store, g); err != nil {
		return Group{}, err
	}
	if err := allow(ctx, s.limits.MemberResets, userID.String()+":"+channelID.String(), "your resets of the channel's group"); err != nil {
		return Group{}, err
	}
	return g, allow(ctx, s.limits.Resets, channelID.String(), "resets of the channel's group")
}

// replace drops the old generation's seats and welcomes and the commits
// of the generations before it, and puts next in its place, with deviceID
// its one seat.
func replace(ctx context.Context, tx Store, next Group, deviceID uuid.UUID) error {
	seats, err := tx.Seats(ctx, next.ChannelID)
	if err != nil {
		return err
	}
	old := make([]uuid.UUID, len(seats))
	for i, seat := range seats {
		old[i] = seat.DeviceID
	}
	steps := []func() error{
		func() error { return tx.RemoveSeats(ctx, next.ChannelID, old) },
		func() error { return tx.DeleteWelcomesAfter(ctx, next.ChannelID, 0) },
		func() error { return tx.DeleteCommitsBefore(ctx, next.ChannelID, next.Generation-1) },
		func() error { return tx.SetGroup(ctx, next) },
		func() error { return tx.AddSeats(ctx, next.ChannelID, []uuid.UUID{deviceID}) },
		func() error {
			return tx.Emit(ctx, encryption.Event{Type: encryption.GroupCommitted, ChannelID: next.ChannelID})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// reported refuses a reset of a group none of whose commits stands
// reported: a reset is for a commit members could not apply.
func reported(ctx context.Context, store Store, g Group) error {
	ok, err := store.HasReports(ctx, g.ChannelID, g.Generation)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: no commit of the group is reported; report the one your device cannot apply first", encryption.ErrConflict)
	}
	return nil
}
