// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// DeleteThreads implements chat.Store; the caller runs it in InTx. The
// rows that refer to a message go first, the replies before their roots.
func (s *Store) DeleteThreads(ctx context.Context, roots []uuid.UUID, at time.Time) (int, error) {
	ids, err := s.q(ctx).ThreadMessages(ctx, roots)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	if err := s.q(ctx).ReleaseAttachmentsOf(ctx, gen.ReleaseAttachmentsOfParams{At: at, Ids: ids}); err != nil {
		return 0, err
	}
	for _, del := range []func(context.Context, []uuid.UUID) error{
		s.q(ctx).DeleteReactionsOf, s.q(ctx).DeleteAcknowledgementsOf, s.q(ctx).DeleteMentionsOf, s.q(ctx).DeleteBroadcastsOf, s.q(ctx).DeletePinsOf,
		s.q(ctx).DeleteSavesOf, s.q(ctx).DeleteThreadReadsOf, s.q(ctx).UnlinkQuotesOf, s.q(ctx).DeleteVersionsOf, s.q(ctx).RecordExpiredOrigins,
		s.q(ctx).DeleteInteractionAnswersOf, s.q(ctx).DeleteInteractionsOf,
	} {
		if err := del(ctx, ids); err != nil {
			return 0, err
		}
	}
	replies, err := s.q(ctx).DeleteRepliesOf(ctx, ids)
	if err != nil {
		return 0, err
	}
	rest, err := s.q(ctx).DeleteRootsOf(ctx, ids)
	return int(replies + rest), err
}

// MessagesByAuthor implements chat.Store.
func (s *Store) MessagesByAuthor(ctx context.Context, authorID, before uuid.UUID, limit int) ([]chat.Message, error) {
	rows, err := s.q(ctx).MessagesByAuthor(ctx, gen.MessagesByAuthorParams{AuthorID: authorID, ID: before, Limit: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]chat.Message, len(rows))
	for i, r := range rows {
		out[i] = schema.Message(r)
	}
	return out, nil
}

// CommandsByUser implements chat.Store.
func (s *Store) CommandsByUser(ctx context.Context, userID, before uuid.UUID, limit int) ([]chat.Message, error) {
	rows, err := s.q(ctx).CommandsByUser(ctx, gen.CommandsByUserParams{UserID: userID.String(), Before: before, Max: safecast.IntToInt32(min(limit, 1000))})
	if err != nil {
		return nil, err
	}
	out := make([]chat.Message, len(rows))
	for i, r := range rows {
		out[i] = schema.Message(r)
	}
	return out, nil
}

// ReactionsByUser implements chat.Store.
func (s *Store) ReactionsByUser(ctx context.Context, userID uuid.UUID) ([]chat.Reaction, error) {
	rows, err := s.q(ctx).ReactionsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Reaction, len(rows))
	for i, r := range rows {
		out[i] = chat.Reaction{MessageID: r.MessageID, Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// OwnedChannels implements chat.Store.
func (s *Store) OwnedChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).OwnedChannels(ctx, userID)
}

// MakeOwner implements chat.Store.
func (s *Store) MakeOwner(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error {
	return s.q(ctx).MakeOwner(ctx, gen.MakeOwnerParams{ChannelID: channelID, UserID: userID, JoinedAt: at})
}

// ErasePersonal implements chat.Store; in InTx.
func (s *Store) ErasePersonal(ctx context.Context, userID uuid.UUID, h chat.Held) error {
	q, a := s.q(ctx), heldArgs(h)
	// Their choices on open anonymous polls still count, under no key;
	// that they voted stays only where a hold keeps it. The polls are
	// locked first, so a closing waits for the whole erasure.
	if err := s.eraseOpenVotes(ctx, userID, h); err != nil {
		return err
	}
	if err := q.DeleteAnswersBy(ctx, gen.DeleteAnswersByParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}); err != nil {
		return err
	}
	if err := q.DeleteVotesBy(ctx, gen.DeleteVotesByParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}); err != nil {
		return err
	}
	ballots := gen.DeleteSealedBallotsByParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := q.DeleteSealedBallotsBy(ctx, ballots); err != nil {
		return err
	}
	if err := q.LockAnonymousPollsVotedBy(ctx, userID); err != nil {
		return err
	}
	tokens := gen.EraseBallotTokensOfParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}
	if err := q.EraseBallotTokensOf(ctx, tokens); err != nil {
		return err
	}
	if err := q.EraseLeaverOf(ctx, gen.EraseLeaverOfParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}); err != nil {
		return err
	}
	for _, del := range []func(context.Context, uuid.UUID) error{
		q.DeleteStatusOf, q.DeleteSavedOf, q.DeleteThreadFollowsOf,
		q.DeleteHandRemovalsOf, q.DeleteMemberGroupsOf, q.DeleteUserChangesOf,
		q.DeleteBallotKeyOf,
	} {
		if err := del(ctx, userID); err != nil {
			return err
		}
	}
	return nil
}
