// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package deciding pages through what waits for whoever posts in a
// conversation (notify's listProposals): a module keeps proposals by their
// conversation, and a person decides those of the ones they may post in.
package deciding

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// channelsPage is the page size the caller's conversations are read with.
const channelsPage = 200

// Chat is what Waiting needs of conversations, for the caller in the context.
type Chat interface {
	MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error)
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
}

// Key is a proposal's conversation and its place in the list: oldest
// first, then by id.
type Key struct {
	ChannelID uuid.UUID
	At        time.Time
	ID        uuid.UUID
}

// Kept reads up to limit proposals of conversations behind a place.
type Kept[T any] func(ctx context.Context, channels []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]T, error)

// Waiting lists up to limit proposals that p, a person, decides, oldest
// first behind after: in after.ChannelID when it is not zero, else in every
// conversation they are in. A shorter page says none follow.
func Waiting[T any](ctx context.Context, c Chat, p identity.Principal, after Key, limit int, kept Kept[T], keyOf func(T) Key) ([]T, error) {
	channels, err := channelsOf(ctx, c, p, after.ChannelID)
	if err != nil || len(channels) == 0 {
		return nil, err
	}
	// Where the caller may not post is dropped before the page is cut.
	posts := map[uuid.UUID]bool{}
	var out []T
	for len(out) < limit {
		page, err := kept(ctx, channels, after.At, after.ID, limit)
		if err != nil {
			return nil, err
		}
		for _, one := range page {
			may, err := mayPost(ctx, c, posts, keyOf(one).ChannelID)
			if err != nil {
				return nil, err
			}
			if may && len(out) < limit {
				out = append(out, one)
			}
		}
		if len(page) < limit {
			break
		}
		after = keyOf(page[len(page)-1])
	}
	return out, nil
}

// mayPost is whether the caller may post in channelID, asked of chat once
// per channel (known). Nothing waits in an end-to-end encrypted one, whose
// text no module reads.
func mayPost(ctx context.Context, c Chat, known map[uuid.UUID]bool, channelID uuid.UUID) (bool, error) {
	if posts, ok := known[channelID]; ok {
		return posts, nil
	}
	err := c.CanPost(ctx, channelID, chat.NewMessage{})
	if err != nil && !chat.Unreadable(err) && !errors.Is(err, chat.ErrForbidden) && !errors.Is(err, chat.ErrEncrypted) {
		return false, err
	}
	known[channelID] = err == nil
	return err == nil, nil
}

// channelsOf are the conversations the caller is in: channelID alone when
// it is not zero, else every one.
func channelsOf(ctx context.Context, c Chat, p identity.Principal, channelID uuid.UUID) ([]uuid.UUID, error) {
	if channelID != (uuid.UUID{}) {
		if !p.Reaches(channelID) {
			return nil, nil
		}
		return []uuid.UUID{channelID}, nil
	}
	var out []uuid.UUID
	after := uuid.UUID{}
	for {
		page, err := c.MyChannels(ctx, after, channelsPage, nil)
		if err != nil {
			return nil, err
		}
		for _, c := range page.Items {
			out = append(out, c.ID)
		}
		if page.Next == (uuid.UUID{}) {
			return out, nil
		}
		after = page.Next
	}
}
