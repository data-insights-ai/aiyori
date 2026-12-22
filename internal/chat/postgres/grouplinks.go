// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

func toLink(l gen.ChatChannelGroup) grouplinks.Link {
	return grouplinks.Link{
		ChannelID: l.ChannelID, GroupID: l.GroupID, Default: l.IsDefault,
		LinkedBy: l.LinkedBy, LinkedAs: grouplinks.Right(l.LinkedAs), LinkedAt: l.LinkedAt,
	}
}

func toLinks(rows []gen.ChatChannelGroup, err error) ([]grouplinks.Link, error) {
	out := make([]grouplinks.Link, len(rows))
	for i, l := range rows {
		out[i] = toLink(l)
	}
	return out, schema.Err(err)
}

// LinkGroup implements grouplinks.Store.
func (s *Store) LinkGroup(ctx context.Context, l grouplinks.Link) (bool, error) {
	created, err := s.q(ctx).LinkGroup(ctx, gen.LinkGroupParams{
		ChannelID: l.ChannelID, GroupID: l.GroupID, IsDefault: l.Default,
		LinkedBy: l.LinkedBy, LinkedAs: string(l.LinkedAs), LinkedAt: l.LinkedAt,
	})
	return created, schema.Err(err)
}

// UnlinkGroup implements grouplinks.Store.
func (s *Store) UnlinkGroup(ctx context.Context, channelID, groupID uuid.UUID) (bool, error) {
	rows, err := s.q(ctx).UnlinkGroup(ctx, gen.UnlinkGroupParams{ChannelID: channelID, GroupID: groupID})
	return rows == 1, err
}

// GroupLink implements grouplinks.Store.
func (s *Store) GroupLink(ctx context.Context, channelID, groupID uuid.UUID) (grouplinks.Link, error) {
	l, err := s.q(ctx).GroupLink(ctx, gen.GroupLinkParams{ChannelID: channelID, GroupID: groupID})
	return toLink(l), schema.Err(err)
}

// GroupLinksOfChannel implements grouplinks.Store.
func (s *Store) GroupLinksOfChannel(ctx context.Context, channelID uuid.UUID) ([]grouplinks.Link, error) {
	return toLinks(s.q(ctx).GroupLinksOfChannel(ctx, channelID))
}

// GroupLinksOfGroup implements grouplinks.Store.
func (s *Store) GroupLinksOfGroup(ctx context.Context, groupID uuid.UUID) ([]grouplinks.Link, error) {
	return toLinks(s.q(ctx).GroupLinksOfGroup(ctx, groupID))
}

// AddMemberGroup implements grouplinks.Store.
func (s *Store) AddMemberGroup(ctx context.Context, channelID, userID, groupID uuid.UUID) error {
	return s.q(ctx).AddMemberGroup(ctx, gen.AddMemberGroupParams{ChannelID: channelID, UserID: userID, GroupID: groupID})
}

// LeaveGroup implements grouplinks.Store.
func (s *Store) LeaveGroup(ctx context.Context, channelID, groupID uuid.UUID, people []uuid.UUID) (leave, stay []uuid.UUID, err error) {
	rows, err := s.q(ctx).LeaveGroup(ctx, gen.LeaveGroupParams{ChannelID: channelID, GroupID: groupID, People: people})
	for _, r := range rows {
		if r.Leaves {
			leave = append(leave, r.UserID)
		} else {
			stay = append(stay, r.UserID)
		}
	}
	return leave, stay, err
}

// Unfollowed implements grouplinks.Store.
func (s *Store) Unfollowed(ctx context.Context) ([]grouplinks.Followed, error) {
	rows, err := s.q(ctx).Unfollowed(ctx)
	out := make([]grouplinks.Followed, len(rows))
	for i, r := range rows {
		out[i] = grouplinks.Followed(r)
	}
	return out, err
}

// MemberGroups implements grouplinks.Store.
func (s *Store) MemberGroups(ctx context.Context, channelID, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).MemberGroups(ctx, gen.MemberGroupsParams{ChannelID: channelID, UserID: userID})
}

// MemberGroupsOfChannel implements grouplinks.Store.
func (s *Store) MemberGroupsOfChannel(ctx context.Context, channelID uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	rows, err := s.q(ctx).MemberGroupsOfChannel(ctx, channelID)
	out := map[uuid.UUID][]uuid.UUID{}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], r.GroupID)
	}
	return out, err
}

// ChannelsThroughGroup implements grouplinks.Store.
func (s *Store) ChannelsThroughGroup(ctx context.Context, groupID, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).ChannelsThroughGroup(ctx, gen.ChannelsThroughGroupParams{GroupID: groupID, UserID: userID})
}

// ForgetHandRemovals implements grouplinks.Store.
func (s *Store) ForgetHandRemovals(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error {
	return s.q(ctx).ForgetHandRemovals(ctx, gen.ForgetHandRemovalsParams{ChannelID: channelID, UserIds: userIDs})
}

// MarkRemovedByHand implements channels.Store.
func (s *Store) MarkRemovedByHand(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkRemovedByHand(ctx, gen.MarkRemovedByHandParams{ChannelID: channelID, UserID: userID, RemovedAt: at})
}

// MarkAddedByHand implements channels.Store.
func (s *Store) MarkAddedByHand(ctx context.Context, channelID, userID uuid.UUID) (bool, error) {
	if err := s.q(ctx).ForgetHandRemoval(ctx, gen.ForgetHandRemovalParams{ChannelID: channelID, UserID: userID}); err != nil {
		return false, err
	}
	forgotten, err := s.q(ctx).ForgetMemberGroups(ctx, gen.ForgetMemberGroupsParams{ChannelID: channelID, UserID: userID})
	return forgotten > 0, err
}

// RemovedByHand implements grouplinks.Store.
func (s *Store) RemovedByHand(ctx context.Context, channelID, userID uuid.UUID) (time.Time, bool, error) {
	at, err := s.q(ctx).RemovedByHand(ctx, gen.RemovedByHandParams{ChannelID: channelID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// LinkedGroupIDs implements channels.Store.
func (s *Store) LinkedGroupIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).LinkedGroupIDs(ctx, channelID)
}

// GroupLinksByLinker implements grouplinks.Store.
func (s *Store) GroupLinksByLinker(ctx context.Context, userID uuid.UUID) ([]grouplinks.Link, error) {
	return toLinks(s.q(ctx).GroupLinksByLinker(ctx, userID))
}

// HoldLinksAsManager implements channels.Store.
func (s *Store) HoldLinksAsManager(ctx context.Context, channelID, userID uuid.UUID) error {
	return s.q(ctx).HoldLinksAsManager(ctx, gen.HoldLinksAsManagerParams{ChannelID: channelID, LinkedBy: userID})
}
