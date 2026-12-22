// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package grouplinks is channels following groups (docs/explanation/user-groups.md): a channel's
// owner or an admin links a group, whose members then join the channel
// and leave it with the group. Chat records each group a member came
// through; a member who came by hand stays. The groups module tells it of
// a member's change (Follow), after the group's commit, through the
// module's queue. It builds on chat's kernel and the channels' part.
package grouplinks

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// Service is the channels' linked groups.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the part on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}

// Named is a link with its group's name.
type Named struct {
	Link
	Name string
}

// Links are the channel's linked groups, for whoever reads the channel.
func (s *Service) Links(ctx context.Context, channelID uuid.UUID) ([]Named, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return nil, err
	}
	links, err := s.store.GroupLinksOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	return s.named(ctx, links)
}

// Through are, for each of the channel's members who came through linked
// groups, those groups; for whoever reads the channel.
func (s *Service) Through(ctx context.Context, channelID uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return nil, err
	}
	return s.store.MemberGroupsOfChannel(ctx, channelID)
}

func (s *Service) named(ctx context.Context, links []Link) ([]Named, error) {
	ids := make([]uuid.UUID, len(links))
	for i, l := range links {
		ids[i] = l.GroupID
	}
	names, err := s.k.GroupNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("name the groups: %w", err)
	}
	out := make([]Named, len(links))
	for i, l := range links {
		out[i] = Named{Link: l, Name: names[l.GroupID]}
	}
	return out, nil
}

// Link links the group to the channel; an admin may, the owner of a
// public channel, and the owner of a private one who manages the group
// (mayLink). Only an admin makes it a default link. It all happens while
// the groups module holds the group, as it holds it when it follows a
// member's change or checks the links made under a manager's right: the
// right is read under the lock and the link stored in it, then the group's
// members join, so a member who joins or leaves meanwhile, or a change of
// who manages the group, waits, and its event, heard after, finds the
// link. Of a large group only the first channels.AtOnce join here: every
// join locks the channel until the end, and posting waits for it. The
// groups module brings the rest after the commit (FollowLater), each in a
// transaction of its own, and goes on after a crash.
func (s *Service) Link(ctx context.Context, channelID, groupID uuid.UUID, isDefault bool) (Named, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return Named{}, err
	}
	if err := mayKeep(a, isDefault); err != nil {
		return Named{}, err
	}
	if a.Channel.Encrypted {
		return Named{}, fmt.Errorf("%w: an encrypted channel takes no group links", chat.ErrForbidden)
	}
	if was, err := s.store.GroupLink(ctx, channelID, groupID); err == nil && was.Default && !a.Admin() {
		return Named{}, chat.ErrForbidden
	}
	l := Link{ChannelID: channelID, GroupID: groupID, Default: isDefault, LinkedBy: a.Caller.UserID, LinkedAt: s.k.Now()}
	var created bool
	err = s.k.LockGroups(ctx, []uuid.UUID{groupID}, func(ctx context.Context, locked map[uuid.UUID]chat.LockedGroup) error {
		g, ok := locked[groupID]
		if !ok {
			return errNoGroup
		}
		if created, err = s.storeLink(ctx, a, &l, g.Manager); err != nil {
			return err
		}
		// The channel is held from here on: who is missing is read after an
		// unlink that ended just before, and removals by hand are forgotten
		// in the order a removal takes them.
		missing, err := s.missing(ctx, l, g.People)
		if err != nil {
			return err
		}
		first := missing[:min(channels.AtOnce, len(missing))]
		if err := s.joinLater(ctx, l, missing[len(first):]); err != nil {
			return err
		}
		for _, userID := range first {
			if err := s.join(ctx, channelID, groupID, userID, time.Time{}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Named{}, err
	}
	s.k.Record(ctx, a.Caller, audit.ChannelGroupLinked, chat.ChannelTarget(channelID),
		map[string]string{"group": groupID.String(), "default": strconv.FormatBool(isDefault), "new": strconv.FormatBool(created)})
	named, err := s.named(ctx, []Link{l})
	if err != nil {
		return Named{}, err
	}
	return named[0], nil
}

// missing are those of people whom the link has yet to bring in or to
// note as coming through its group: not who is in by hand, nor who came
// through it already.
func (s *Service) missing(ctx context.Context, l Link, people []uuid.UUID) ([]uuid.UUID, error) {
	members, err := s.store.MembersOfChannel(ctx, l.ChannelID)
	if err != nil {
		return nil, err
	}
	through, err := s.store.MemberGroupsOfChannel(ctx, l.ChannelID)
	if err != nil {
		return nil, err
	}
	done := map[uuid.UUID]bool{}
	for _, m := range members {
		groups := through[m.UserID]
		done[m.UserID] = len(groups) == 0 || slices.Contains(groups, l.GroupID)
	}
	return slices.DeleteFunc(slices.Clone(people), func(id uuid.UUID) bool { return done[id] }), nil
}

// joinLater leaves people to a later Follow, holding the channel. A new link brings in who was
// taken out by hand before it, so that is forgotten: Follow would keep
// them out.
func (s *Service) joinLater(ctx context.Context, l Link, people []uuid.UUID) error {
	if len(people) == 0 {
		return nil
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		if err := tx.ForgetHandRemovals(ctx, l.ChannelID, people); err != nil {
			return err
		}
		return s.k.FollowLater(ctx, l.GroupID, people)
	})
}

// storeLink stores the link in the channel's lock, checked again on the
// channel as it is then, with the group's manager as the lock read it:
// making a channel private takes the same locks and checks its links, so
// a link read on a public channel cannot land on one made private
// meanwhile.
func (s *Service) storeLink(ctx context.Context, a chat.Access, l *Link, manager uuid.UUID) (bool, error) {
	var created bool
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		c, err := tx.ChannelForUpdate(ctx, l.ChannelID)
		if err != nil {
			return err
		}
		a.Channel = c
		if l.LinkedAs, err = mayLink(a, l.Default, manager); err != nil {
			return err
		}
		if created, err = tx.LinkGroup(ctx, *l); err != nil {
			return err
		}
		events.Add(chat.ChannelEvent(chat.GroupLinksChanged, l.ChannelID))
		return nil
	})
	return created, err
}

var errNoGroup = fmt.Errorf("%w: groupId: no such group", chat.ErrInvalidInput)

// Unlink removes the link, its channel's owner or an admin; a default
// link only an admin. Those who came only through the group leave, of a
// large one most of them just after (unlinkIf).
func (s *Service) Unlink(ctx context.Context, channelID, groupID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	l, err := s.store.GroupLink(ctx, channelID, groupID)
	if err != nil {
		return err
	}
	if err := mayKeep(a, l.Default); err != nil {
		return err
	}
	if err := s.unlink(ctx, l); err != nil {
		return err
	}
	s.k.Record(ctx, a.Caller, audit.ChannelGroupUnlinked, chat.ChannelTarget(channelID), map[string]string{"group": groupID.String()})
	return nil
}

// mayLink is an admin, or the channel's owner: of a public channel for any
// group, of a private one only for a group they manage (manager, as the
// group's lock read it), as a link brings the group's members into it. A
// default link is an admin's; never in a direct conversation or an
// archived channel. It gives the right the link is made under.
func mayLink(a chat.Access, isDefault bool, manager uuid.UUID) (Right, error) {
	if err := mayKeep(a, isDefault); err != nil {
		return "", err
	}
	if a.Channel.Encrypted {
		// A link brings people in by the server's word, now and as the
		// group changes; in an encrypted channel only a member adds someone,
		// from their browser (ADR 0006).
		return "", fmt.Errorf("%w: an encrypted channel takes no group links", chat.ErrForbidden)
	}
	switch {
	case a.Admin():
		return RightAdmin, nil
	case a.Channel.Kind != chat.KindPrivate:
		return RightOwner, nil
	case manager != a.Caller.UserID:
		return "", chat.ErrForbidden
	}
	return RightManager, nil
}

// errEncrypted refuses a group link of an end-to-end encrypted channel.
var errEncrypted = fmt.Errorf("%w: an end-to-end encrypted channel links no group; add its members by hand", chat.ErrConflict)

// mayKeep is the channel's owner or an admin, an admin alone for a default
// link; never in a direct conversation or an archived channel, nor in an
// end-to-end encrypted one, whose members its owners choose themselves:
// a group's manager would decide who reads it (ADR 0006).
func mayKeep(a chat.Access, isDefault bool) error {
	switch {
	case a.Channel.Kind == chat.KindDirect, isDefault && !a.Admin(), !a.Owner() && !a.Admin():
		return chat.ErrForbidden
	case a.Channel.Archived():
		return chat.ErrArchived
	case a.Channel.Encrypted:
		return errEncrypted
	}
	return nil
}
