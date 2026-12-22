// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// Link is a group a channel follows: its members join the channel and
// leave it with the group. A default link is an admin's, which only an
// admin removes.
type Link struct {
	ChannelID, GroupID uuid.UUID
	Default            bool
	// LinkedBy holds the link under the right LinkedAs.
	LinkedBy uuid.UUID
	LinkedAs Right
	LinkedAt time.Time
}

// Right is what let LinkedBy link (docs/explanation/user-groups.md). A manager's link is checked
// again when the right may have gone: the group changed, the linker left
// the channel, or their account was disabled or erased.
type Right string

// The rights a link is held under: a workspace admin linked it, an owner
// of the channel did, or a manager of the group did, whose right is
// checked again when it may have gone (Right).
const (
	RightAdmin   Right = "admin"
	RightOwner   Right = "owner"
	RightManager Right = "manager"
)

// Followed is a channel and a group its members came through.
type Followed struct{ ChannelID, GroupID uuid.UUID }

// Store is what the links keep in chat's database: the channels' store
// with the links and the groups each member came through; chat's postgres
// store implements it.
type Store interface {
	channels.Store
	// LinkGroup stores l, or sets whether the link is a default one, and
	// reports whether it is new.
	LinkGroup(ctx context.Context, l Link) (bool, error)
	// UnlinkGroup removes the link; false when there was none.
	UnlinkGroup(ctx context.Context, channelID, groupID uuid.UUID) (bool, error)
	// GroupLink is one link; chat.ErrNotFound when there is none.
	GroupLink(ctx context.Context, channelID, groupID uuid.UUID) (Link, error)
	// GroupLinksOfChannel are a channel's links, oldest first;
	// GroupLinksOfGroup a group's, by channel.
	GroupLinksOfChannel(ctx context.Context, channelID uuid.UUID) ([]Link, error)
	GroupLinksOfGroup(ctx context.Context, groupID uuid.UUID) ([]Link, error)
	// GroupLinksByLinker are the links an account holds, by channel.
	GroupLinksByLinker(ctx context.Context, userID uuid.UUID) ([]Link, error)
	// AddMemberGroup notes that the member came through the group.
	AddMemberGroup(ctx context.Context, channelID, userID, groupID uuid.UUID) error
	// LeaveGroup forgets that people came to the channel through the group,
	// everyone who did for nil. It returns, by id, those nothing else keeps
	// there, who are to leave, and those who stay: they came through
	// another group too, or own the channel.
	LeaveGroup(ctx context.Context, channelID, groupID uuid.UUID, people []uuid.UUID) (leave, stay []uuid.UUID, err error)
	// Unfollowed are the channels with members noted as coming through a
	// group that is not linked there, each with that group, by channel.
	Unfollowed(ctx context.Context) ([]Followed, error)
	// MemberGroups are the groups the member came through; none for one
	// who came by hand.
	MemberGroups(ctx context.Context, channelID, userID uuid.UUID) ([]uuid.UUID, error)
	// MemberGroupsOfChannel are, for each member who came through a group,
	// those groups.
	MemberGroupsOfChannel(ctx context.Context, channelID uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)
	// ChannelsThroughGroup are the channels the person came to through the
	// group, linked still or not.
	ChannelsThroughGroup(ctx context.Context, groupID, userID uuid.UUID) ([]uuid.UUID, error)
	// ForgetHandRemovals forgets that the people were taken out of the
	// channel by hand.
	ForgetHandRemovals(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error
	// RemovedByHand is when the person was last taken out of the channel
	// by hand; false when they were not, or were added by hand since.
	RemovedByHand(ctx context.Context, channelID, userID uuid.UUID) (time.Time, bool, error)
}
