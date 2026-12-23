// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Join adds the account to the group in tx and writes EventMemberAdded,
// so the linked channels follow; false when it was in already. Every
// change of a group's members goes through Join and Part.
func Join(ctx context.Context, tx Store, groupID, userID uuid.UUID, at time.Time) (bool, error) {
	added, err := tx.AddMember(ctx, groupID, userID, at)
	if err != nil || !added {
		return added, err
	}
	return true, tx.EmitMembers(ctx, groupID, true, userID)
}

// Part takes the account out of the group in tx and writes
// EventMemberRemoved; false when it was not in.
func Part(ctx context.Context, tx Store, groupID, userID uuid.UUID) (bool, error) {
	removed, err := tx.RemoveMember(ctx, groupID, userID)
	if err != nil || !removed {
		return removed, err
	}
	return true, tx.EmitMembers(ctx, groupID, false, userID)
}

// emptied writes EventMemberRemoved for every member of a group about to
// be deleted.
func emptied(ctx context.Context, tx Store, groupID uuid.UUID) error {
	members, err := tx.Members(ctx, []uuid.UUID{groupID})
	if err != nil {
		return err
	}
	return tx.EmitMembers(ctx, groupID, false, members[groupID]...)
}

// LockGroups implements chat.Groups: fn gets the groups of ids that
// exist while they are locked shared, in the order of their ids, as Follow
// holds one, so a change of them waits and its own event, heard after,
// finds the link that fn made (docs/explanation/user-groups.md). Recheck takes a group in the
// conflicting mode, so a link being made under a manager's right is
// checked after it is stored. It checks no caller.
func (s *Service) LockGroups(ctx context.Context, ids []uuid.UUID, fn func(context.Context, map[uuid.UUID]chat.LockedGroup) error) error {
	ids = slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare)
	ids = slices.Compact(ids)
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var found []Group
		for _, id := range ids {
			g, err := tx.Share(ctx, id)
			if errors.Is(err, identity.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			found = append(found, g)
		}
		locked, err := s.lockedGroups(ctx, tx, found)
		if err != nil {
			return err
		}
		return fn(ctx, locked)
	})
}

// lockedGroups reads the groups' enabled people and managers in tx.
func (s *Service) lockedGroups(ctx context.Context, tx Store, found []Group) (map[uuid.UUID]chat.LockedGroup, error) {
	ids := make([]uuid.UUID, len(found))
	for i, g := range found {
		ids[i] = g.ID
	}
	members, err := tx.Members(ctx, ids)
	if err != nil {
		return nil, err
	}
	locked := make(map[uuid.UUID]chat.LockedGroup, len(found))
	for _, g := range found {
		people, err := s.p.People.InsidersOf(ctx, members[g.ID])
		if err != nil {
			return nil, fmt.Errorf("read the members' accounts: %w", err)
		}
		manager, err := s.manager(ctx, g)
		if err != nil {
			return nil, err
		}
		locked[g.ID] = chat.LockedGroup{Name: g.DisplayName, People: people, Manager: manager}
	}
	return locked, nil
}

// manager is the account that changes the group by hand: its creator,
// while nothing manages it, SCIM or a claim, and their account
// is an enabled person's; zero for none.
func (s *Service) manager(ctx context.Context, g Group) (uuid.UUID, error) {
	if g.ManagedBy != nil || g.ClaimProvider != nil {
		return uuid.UUID{}, nil
	}
	insiders, err := s.p.People.InsidersOf(ctx, []uuid.UUID{g.CreatedBy})
	if err != nil || len(insiders) != 1 {
		return uuid.UUID{}, err
	}
	return g.CreatedBy, nil
}

// FollowLater implements chat.Groups: it writes EventMemberAdded for each
// of people in the caller's transaction, so the module follows them after
// the commit (Follow) as after a change of the group. A link to a large
// group brings its people in this way. It checks no caller.
func (s *Service) FollowLater(ctx context.Context, groupID uuid.UUID, people []uuid.UUID) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		return tx.EmitMembers(ctx, groupID, true, people...)
	})
}

// Sweep takes out of every channel who came through a group it follows no
// more, and returns how many left (Channels.Sweep).
func (s *Service) Sweep(ctx context.Context) (int, error) {
	if s.p.Channels == nil {
		return 0, nil
	}
	return s.p.Channels.Sweep(ctx)
}

// Recheck has chat check the group's links made under its manager's
// right, as the module hears that the group changed (EventUpdated): a
// claim or a provider may manage it now. It holds the group for update,
// so a link being made under the lock (LockGroups) is stored before chat reads
// the links, and one made after reads the right as it is now. A deleted
// group's links go.
func (s *Service) Recheck(ctx context.Context, groupID uuid.UUID) error {
	if s.p.Channels == nil {
		return nil
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		g, err := tx.ForUpdate(ctx, groupID)
		if errors.Is(err, identity.ErrNotFound) {
			return s.p.Channels.Forget(ctx, groupID)
		} else if err != nil {
			return err
		}
		manager, err := s.manager(ctx, g)
		if err != nil {
			return err
		}
		return s.p.Channels.Recheck(ctx, groupID, manager)
	})
}

// RecheckLinker has chat check the links an account made as a group's
// manager, as the module hears that it left a channel (zero channel: was
// disabled or erased). It holds the groups the account created for
// update, in the order of their ids, as Recheck holds one: only those
// can it have linked as their manager.
func (s *Service) RecheckLinker(ctx context.Context, userID, channelID uuid.UUID) error {
	if s.p.Channels == nil {
		return nil
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		all, err := tx.All(ctx)
		if err != nil {
			return err
		}
		all = slices.DeleteFunc(all, func(g Group) bool { return g.CreatedBy != userID })
		slices.SortFunc(all, func(a, b Group) int { return a.ID.Compare(b.ID) })
		var manages []uuid.UUID
		for _, g := range all {
			if g, err = tx.ForUpdate(ctx, g.ID); errors.Is(err, identity.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			if manager, err := s.manager(ctx, g); err != nil {
				return err
			} else if manager == userID {
				manages = append(manages, g.ID)
			}
		}
		return s.p.Channels.RecheckLinker(ctx, userID, channelID, manages)
	})
}

// Follow has the channels linked to the group follow the account, as the
// module hears EventMemberAdded or EventMemberRemoved: it reads whether
// the account is in the group now and tells chat, locking the group
// shared meanwhile, so a later change of the group waits and its own
// event, heard after, reads what it left. The order of the events does not
// matter, and hearing one twice changes nothing. A deleted group's links
// go (Channels.Forget), and the account leaves the channels it came to
// through it. A disabled member stays in the channels, as they
// stay in the group.
func (s *Service) Follow(ctx context.Context, groupID, userID uuid.UUID) error {
	if s.p.Channels == nil {
		return nil
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if _, err := tx.Share(ctx, groupID); errors.Is(err, identity.ErrNotFound) {
			if err := s.p.Channels.Forget(ctx, groupID); err != nil {
				return err
			}
			return s.p.Channels.Follow(ctx, groupID, userID, false, time.Time{})
		} else if err != nil {
			return err
		}
		since, member, err := tx.MemberSince(ctx, groupID, userID)
		if err != nil {
			return err
		}
		return s.p.Channels.Follow(ctx, groupID, userID, member, since)
	})
}
