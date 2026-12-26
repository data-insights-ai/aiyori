// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertSealedPoll implements chat.Store; the caller runs it in InTx.
func (s *Store) InsertSealedPoll(ctx context.Context, p chat.SealedPoll) error {
	return schema.Err(s.q(ctx).InsertSealedPoll(ctx, gen.InsertSealedPollParams{
		MessageID: p.MessageID, Votes: string(p.Votes), Ballot: string(p.Ballot), ClosesAt: p.ClosesAt,
	}))
}

// SealedPollsOf implements chat.Store.
func (s *Store) SealedPollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.SealedPoll, error) {
	rows, err := s.q(ctx).SealedPollsOf(ctx, ids)
	out := make(map[uuid.UUID]chat.SealedPoll, len(rows))
	for _, r := range rows {
		out[r.MessageID] = toSealedPoll(r)
	}
	if err != nil || len(rows) == len(ids) {
		return out, err
	}
	anonymous, err := s.q(ctx).SealedAnonymousPollsOf(ctx, ids)
	for _, r := range anonymous {
		out[r.MessageID] = anonymousPoll(r.MessageID, r.Votes, r.ClosesAt, r.ClosedAt)
	}
	return out, err
}

// BallotCounts implements chat.Store.
func (s *Store) BallotCounts(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.BallotCount, error) {
	rows, err := s.q(ctx).SealedBallotCounts(ctx, gen.SealedBallotCountsParams{Ids: ids, Caller: caller})
	out := make(map[uuid.UUID]chat.BallotCount, len(rows))
	for _, r := range rows {
		out[r.MessageID] = chat.BallotCount{Voters: int(r.Voters), Voted: r.Voted}
	}
	if err != nil || len(rows) == len(ids) {
		return out, err
	}
	anonymous, err := s.q(ctx).AnonymousBallotCounts(ctx, gen.AnonymousBallotCountsParams{Ids: ids, Caller: caller})
	for _, r := range anonymous {
		out[r.MessageID] = chat.BallotCount{Voters: int(r.Voters), Voted: r.Voted}
	}
	return out, err
}

// DeleteSealedPoll implements chat.Store; the caller runs it in InTx.
func (s *Store) DeleteSealedPoll(ctx context.Context, messageID uuid.UUID) error {
	if err := s.q(ctx).DeleteSealedPoll(ctx, messageID); err != nil {
		return err
	}
	return s.q(ctx).DeleteSealedAnonymousPollsOf(ctx, []uuid.UUID{messageID})
}

// SealedPollForUpdate implements polls.Store.
func (s *Store) SealedPollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.SealedPoll, error) {
	row, err := s.q(ctx).SealedPollForUpdate(ctx, messageID)
	if err != nil {
		return chat.SealedPoll{}, schema.Err(err)
	}
	return toSealedPoll(row), nil
}

// CastSealedBallot implements polls.Store; the caller runs it in InTx,
// with the poll locked.
func (s *Store) CastSealedBallot(ctx context.Context, b chat.SealedBallot, replace, keep bool) (bool, error) {
	q := s.q(ctx)
	n, err := q.InsertSealedBallot(ctx, gen.InsertSealedBallotParams{MessageID: b.MessageID, UserID: b.UserID, Ciphertext: b.Ciphertext, CastAt: b.CastAt})
	if err != nil || n == 1 || !replace {
		return n == 1, schema.Err(err)
	}
	if keep {
		err := q.WithholdReplacedSealedBallot(ctx, gen.WithholdReplacedSealedBallotParams{ReplacedAt: b.CastAt, MessageID: b.MessageID, UserID: b.UserID})
		if err != nil {
			return false, err
		}
	}
	n, err = q.ReplaceSealedBallot(ctx, gen.ReplaceSealedBallotParams{MessageID: b.MessageID, UserID: b.UserID, Ciphertext: b.Ciphertext, CastAt: b.CastAt})
	return n == 1, err
}

// MarkSealedPollClosed implements polls.Store.
func (s *Store) MarkSealedPollClosed(ctx context.Context, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkSealedPollClosed(ctx, gen.MarkSealedPollClosedParams{MessageID: messageID, ClosedAt: &at})
}

// SealedBallotsAfter implements polls.Store.
func (s *Store) SealedBallotsAfter(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.SealedBallot, error) {
	page := gen.SealedBallotsAfterParams{MessageID: messageID, After: after, RowLimit: safecast.IntToInt32(min(limit, 1000))}
	rows, err := s.q(ctx).SealedBallotsAfter(ctx, page)
	out := make([]chat.SealedBallot, len(rows))
	for i, r := range rows {
		out[i] = schema.SealedBallot(r)
	}
	return out, err
}

func toSealedPoll(r gen.ChatSealedPoll) chat.SealedPoll {
	return chat.SealedPoll{MessageID: r.MessageID, Votes: chat.PollVotes(r.Votes), Ballot: chat.PollBallot(r.Ballot), ClosesAt: r.ClosesAt, ClosedAt: r.ClosedAt}
}
