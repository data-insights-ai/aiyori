// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// FollowThread implements chat.Store.
func (s *Store) FollowThread(ctx context.Context, rootID, userID, readID uuid.UUID, refollow bool) error {
	return schema.Err(s.q(ctx).FollowThread(ctx, gen.FollowThreadParams{RootID: rootID, UserID: userID, ReadID: nullable(readID), Refollow: refollow}))
}

// FollowMentioned implements chat.Store.
func (s *Store) FollowMentioned(ctx context.Context, rootID, userID uuid.UUID) error {
	return schema.Err(s.q(ctx).FollowMentioned(ctx, gen.FollowMentionedParams{RootID: rootID, UserID: userID}))
}

// SetThreadFollowing implements reading.Store.
func (s *Store) SetThreadFollowing(ctx context.Context, rootID, userID uuid.UUID, following bool) (bool, error) {
	n, err := s.q(ctx).SetThreadFollowing(ctx, gen.SetThreadFollowingParams{RootID: rootID, UserID: userID, Following: following})
	return n > 0, schema.Err(err)
}

// FollowsAmong implements chat.Store.
func (s *Store) FollowsAmong(ctx context.Context, userID uuid.UUID, rootIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := s.q(ctx).FollowsAmong(ctx, gen.FollowsAmongParams{UserID: userID, Ids: rootIDs})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		out[r.RootID] = r.Following
	}
	return out, nil
}

// MarkThreadRead implements chat.Store.
func (s *Store) MarkThreadRead(ctx context.Context, rootID, userID, readID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).MarkThreadRead(ctx, gen.MarkThreadReadParams{RootID: rootID, UserID: userID, ReadID: &readID, ReadAt: &at})
	return n > 0, err
}

// ThreadsOfUser implements chat.Store.
func (s *Store) ThreadsOfUser(ctx context.Context, q reading.ThreadsQuery) ([]reading.FollowedThread, error) {
	rows, err := s.q(ctx).ThreadsOfUser(ctx, gen.ThreadsOfUserParams{
		UserID: q.UserID, Reach: q.Reach, Roots: q.Roots, PublicReads: q.PublicReads, UnreadOnly: q.UnreadOnly, Before: q.Before,
		RowLimit: safecast.IntToInt32(min(q.Limit, 1000)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]reading.FollowedThread, len(rows))
	for i, r := range rows {
		out[i] = reading.FollowedThread{
			Root: schema.Message(r.ChatMessage), LastReplyID: r.LastReplyID, LastReplyAt: maybe.Value(r.LastReplyAt),
			Unread: int(r.Unread), Seq: r.ThreadSeq,
		}
	}
	return out, nil
}

// SetThreadRead implements chat.Store.
func (s *Store) SetThreadRead(ctx context.Context, rootID, userID, readID uuid.UUID) error {
	return s.q(ctx).SetThreadRead(ctx, gen.SetThreadReadParams{RootID: rootID, UserID: userID, ReadID: nullable(readID)})
}
