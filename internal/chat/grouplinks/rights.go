// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// unlink removes the link in one transaction, in the channel's lock: who
// came only through the group leaves, then the link goes. A join takes the
// same lock and checks the link, so none slips in; a failure changes
// nothing, and a retry does it all. Those who left are audited after. Of
// a large group only channels.AtOnce leave with the link, as posting
// waits for the lock; the groups module takes out the rest after the
// commit (FollowLater), and goes on after a crash.
func (s *Service) unlink(ctx context.Context, l Link) error {
	_, err := s.unlinkIf(ctx, l, func(Link) bool { return true }, nil)
	return err
}

// unlinkIf is unlink when still says the link, as it is in the lock, is
// still the one to remove; false when it was not (gone, or held anew).
// also runs in the same transaction once it is removed.
func (s *Service) unlinkIf(ctx context.Context, l Link, still func(Link) bool, also func(context.Context, Store) error) (bool, error) {
	var left []uuid.UUID
	var withThem map[uuid.UUID][]uuid.UUID
	through, err := s.store.MembersThroughGroup(ctx, l.ChannelID, l.GroupID)
	if err != nil {
		return false, err
	}
	later := through[min(channels.AtOnce, len(through)):]
	removed := false
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		left, removed = left[:0], false
		// Before the channel is locked.
		if len(later) > 0 {
			if err := s.k.FollowLater(ctx, l.GroupID, later); err != nil {
				return err
			}
		}
		if _, err := tx.ChannelForUpdate(ctx, l.ChannelID); err != nil {
			return err
		}
		now, err := tx.GroupLink(ctx, l.ChannelID, l.GroupID)
		if errors.Is(err, chat.ErrNotFound) || err == nil && !still(now) {
			return nil
		} else if err != nil {
			return err
		}
		if left, withThem, err = s.leaveAll(ctx, tx, events, l, later); err != nil {
			return err
		}
		removed = true
		events.Add(chat.ChannelEvent(chat.GroupLinksChanged, l.ChannelID))
		if _, err := tx.UnlinkGroup(ctx, l.ChannelID, l.GroupID); err != nil || also == nil {
			return err
		}
		return also(ctx, tx)
	})
	if err != nil {
		return false, err
	}
	for _, userID := range left {
		s.k.Record(ctx, identity.Principal{}, audit.MemberRemoved, chat.MemberTarget(l.ChannelID, userID),
			map[string]string{"group": l.GroupID.String(), "reason": "group"})
		channels.RecordOwnedLeft(ctx, s.k, identity.Principal{}, l.ChannelID, userID, withThem[userID])
	}
	return removed, nil
}

// leaveAll lets everyone who came through the link's group, but later,
// leave in tx, unless they also came through another group or own the channel, and
// tells them; it returns who left and the service accounts of their own
// that left with them (channels.RemoveWithOwned), by owner.
func (s *Service) leaveAll(ctx context.Context, tx Store, events *chat.Events, l Link, later []uuid.UUID) ([]uuid.UUID, map[uuid.UUID][]uuid.UUID, error) {
	through, err := tx.MembersThroughGroup(ctx, l.ChannelID, l.GroupID)
	if err != nil {
		return nil, nil, err
	}
	var left []uuid.UUID
	withThem := map[uuid.UUID][]uuid.UUID{}
	for _, userID := range through {
		if _, waits := slices.BinarySearchFunc(later, userID, uuid.UUID.Compare); waits {
			continue
		}
		if _, err := tx.DropMemberGroup(ctx, l.ChannelID, userID, l.GroupID); err != nil {
			return nil, nil, err
		}
		rest, err := tx.MemberGroups(ctx, l.ChannelID, userID)
		if err != nil {
			return nil, nil, err
		}
		m, err := tx.Member(ctx, l.ChannelID, userID)
		if err != nil || len(rest) > 0 || m.Role == chat.RoleOwner {
			continue
		}
		owned, err := s.k.Accounts().ServiceAccountsOwnedBy(ctx, userID)
		if err != nil {
			return nil, nil, fmt.Errorf("look up service accounts: %w", err)
		}
		if withThem[userID], err = channels.RemoveWithOwned(ctx, tx, events, l.ChannelID, userID, owned, s.k.Now()); err != nil {
			return nil, nil, err
		}
		if err := tx.Notify(ctx, notice(l.ChannelID, l.GroupID, userID, SourceLeft)); err != nil {
			return nil, nil, err
		}
		left = append(left, userID)
	}
	return left, withThem, nil
}

// Recheck checks the group's links made under a manager's right (ADR
// 0022) and removes those whose right went: the group came to be managed
// by a provider (SCIM or a claim), or its creator no longer manages it.
// The groups module calls it as it hears the group's change, holding the
// group against a link being made, and passes who manages it now (zero
// for none). It checks no caller; running it twice changes nothing.
func (s *Service) Recheck(ctx context.Context, groupID, manager uuid.UUID) error {
	links, err := s.store.GroupLinksOfGroup(ctx, groupID)
	if err != nil {
		return err
	}
	return s.recheckAll(ctx, links, uuid.UUID{}, func(l Link) bool { return l.LinkedBy == manager })
}

// RecheckLinker checks the links the account holds under a manager's
// right, in the channel or (zero) every one, as the account left the
// channel or was disabled or erased. The groups module calls it as it
// hears that, holding the groups the account created, and passes those it
// still manages.
func (s *Service) RecheckLinker(ctx context.Context, userID, channelID uuid.UUID, manages []uuid.UUID) error {
	links, err := s.store.GroupLinksByLinker(ctx, userID)
	if err != nil {
		return err
	}
	return s.recheckAll(ctx, links, channelID, func(l Link) bool { return slices.Contains(manages, l.GroupID) })
}

// recheckAll revokes the manager links (in the channel, zero for every
// one) whose linker no longer manages the group or owns the channel.
func (s *Service) recheckAll(ctx context.Context, links []Link, channelID uuid.UUID, manages func(Link) bool) error {
	for _, l := range links {
		if l.LinkedAs != RightManager || channelID != (uuid.UUID{}) && l.ChannelID != channelID {
			continue
		}
		owns, err := s.owns(ctx, l)
		if err != nil {
			return err
		}
		if owns && manages(l) {
			continue
		}
		if err := s.revoke(ctx, l); err != nil {
			return err
		}
	}
	return nil
}

// owns reports whether the linker still owns the channel.
func (s *Service) owns(ctx context.Context, l Link) (bool, error) {
	m, err := s.store.Member(ctx, l.ChannelID, l.LinkedBy)
	if errors.Is(err, chat.ErrNotFound) {
		return false, nil
	}
	return err == nil && m.Role == chat.RoleOwner, err
}

// revoke removes a link whose right went, as unlink does, unless it was
// held anew meanwhile; it is audited with the reason, and the linker gets
// a notice.
func (s *Service) revoke(ctx context.Context, l Link) error {
	removed, err := s.unlinkIf(ctx, l, func(now Link) bool {
		return now.LinkedAs == RightManager && now.LinkedBy == l.LinkedBy
	}, func(ctx context.Context, tx Store) error {
		return tx.Notify(ctx, notice(l.ChannelID, l.GroupID, l.LinkedBy, SourceUnlinked))
	})
	if err == nil && removed {
		s.k.Record(ctx, identity.Principal{}, audit.ChannelGroupUnlinked, chat.ChannelTarget(l.ChannelID),
			map[string]string{"group": l.GroupID.String(), "reason": "right_lost", "linkedBy": l.LinkedBy.String()})
	}
	return err
}

// LinkedToPrivate reports whether the group is linked to a private
// channel: then only its creator changes its members, as an admin's
// change would let them into the channel (docs/explanation/user-groups.md). The groups module
// asks it holding the group, so no link is made meanwhile. It checks no
// caller.
func (s *Service) LinkedToPrivate(ctx context.Context, groupID uuid.UUID) (bool, error) {
	links, err := s.store.GroupLinksOfGroup(ctx, groupID)
	if err != nil {
		return false, err
	}
	for _, l := range links {
		c, err := s.store.ChannelByID(ctx, l.ChannelID)
		if err != nil {
			return false, err
		}
		if c.Kind == chat.KindPrivate {
			return true, nil
		}
	}
	return false, nil
}
