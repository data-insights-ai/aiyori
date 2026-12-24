// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package channels is the life of chat's conversations: creating a
// channel or a direct conversation, its settings, who is a member, the
// default channels every new member joins, the lists of one's own, public
// and shared channels. Reading one channel and its members stays in the
// root, which every operation on it passes. It builds on chat's kernel
// (chat.Kernel).
package channels

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Memberships lists User's channels after the cursor id After, at most
// Limit. A non-nil Reach keeps only those channels (a key limited to
// channels); a non-nil ReadableBy only the conversations that account
// reads too, public ones only with PublicReads (it is no guest).
type Memberships struct {
	User        uuid.UUID
	Reach       []uuid.UUID
	ReadableBy  *uuid.UUID
	PublicReads bool
	After       uuid.UUID
	Limit       int
}

// Store is what channels keep in chat's database: chat's store with the
// channels' lists and their members; chat's postgres store implements it.
type Store interface {
	chat.Store
	// ChannelsOfUser lists a person's channels (Memberships), by id, with
	// their role and unread count in each.
	ChannelsOfUser(ctx context.Context, l Memberships) ([]chat.ChannelView, error)
	// DefaultChannels lists the channels every new member joins that are
	// not archived, by id.
	DefaultChannels(ctx context.Context) ([]chat.Channel, error)
	// DirectChannelsOf lists the direct conversations the account is a
	// member of, by id.
	DirectChannelsOf(ctx context.Context, userID uuid.UUID) ([]chat.Channel, error)
	// DeleteMembers removes the members; ErrNotFound when one is none.
	DeleteMembers(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error
	// InsertSystemLines stores system messages (chat.SystemLine) of one
	// change together.
	InsertSystemLines(ctx context.Context, lines []chat.Message) error
	// ReadableChannels returns the channels of ids the user reads (members
	// theirs, and public ones with publicReads: the user is no guest) with
	// the user's role; the others are left out.
	ReadableChannels(ctx context.Context, userID uuid.UUID, ids []uuid.UUID, publicReads bool) ([]chat.ChannelView, error)
	// Directory lists the channels to browse as l asks, at most l.Limit:
	// channels the caller is in and the other public ones (none for a
	// guest), never another private one.
	Directory(ctx context.Context, l DirectoryListing) ([]ListedChannel, error)
	// SharedChannels lists the channels, not direct ones, that both accounts
	// are members of, after the cursor id, by id; a non-nil reach keeps
	// only those channels.
	SharedChannels(ctx context.Context, userID, otherID uuid.UUID, reach []uuid.UUID, after uuid.UUID, limit int) ([]chat.Channel, error)
	ChannelByDirectKey(ctx context.Context, key string) (chat.Channel, error)
	// ChannelNameTaken reports whether a channel, an archived one too, has
	// the name.
	ChannelNameTaken(ctx context.Context, name string) (bool, error)
	// InsertChannel stores c; ErrConflict when its name or direct key is taken.
	InsertChannel(ctx context.Context, c chat.Channel) error
	// InsertMember stores m with its read position at the newest message the
	// channel shows; an existing member stays as is.
	InsertMember(ctx context.Context, m chat.Member) error
	// InsertNewMember is InsertMember that reports whether it stored m:
	// false when the account was a member already (a concurrent join).
	InsertNewMember(ctx context.Context, m chat.Member) (bool, error)
	// MarkRemovedByHand notes that the member was taken out by hand at
	// at, so an older group membership brings them back no more (ADR
	// 0022); MarkAddedByHand that they are in by hand: it forgets that and
	// the linked groups they came through, and reports whether there were
	// any.
	MarkRemovedByHand(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error
	MarkAddedByHand(ctx context.Context, channelID, userID uuid.UUID) (through bool, err error)
	// LinkedGroupIDs are the groups linked to the channel, by id.
	LinkedGroupIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// HoldLinksAsManager makes the owners' links of a channel made private
	// the account's, under the right of the groups' manager.
	HoldLinksAsManager(ctx context.Context, channelID, userID uuid.UUID) error
	// SetChannelPosters makes posters the channel's poster list, at at
	// for those it did not name yet.
	SetChannelPosters(ctx context.Context, channelID uuid.UUID, posters []chat.Poster, at time.Time) error
	// ForgetPoster drops p from every poster list and returns the channels
	// that named it.
	ForgetPoster(ctx context.Context, p chat.Poster) ([]uuid.UUID, error)
}

// Service is the conversations' life.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the conversations' life on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
