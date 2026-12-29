// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"bytes"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertAnonymousPoll implements chat.Store; the caller runs it in InTx.
func (s *Store) InsertAnonymousPoll(ctx context.Context, p chat.PostedAnonymousPoll) (bool, error) {
	n, err := s.q(ctx).InsertSealedAnonymousPoll(ctx, gen.InsertSealedAnonymousPollParams{
		MessageID: p.MessageID, Votes: string(p.Votes), ClosesAt: *p.ClosesAt, UserID: p.Author, KeyID: p.KeyID, Since: p.Since, Digest: p.Digest,
	})
	return n == 1, schema.Err(err)
}

// BallotKeyOf implements polls.BlindBox.
func (s *Store) BallotKeyOf(ctx context.Context, userID uuid.UUID, since time.Time) (chat.BallotKey, error) {
	r, err := s.q(ctx).BallotKeyOf(ctx, gen.BallotKeyOfParams{UserID: userID, Since: since})
	return chat.BallotKey{ID: r.ID, Public: r.PublicKey}, schema.Err(err)
}

// DeleteBallotKeys implements polls.BlindBox.
func (s *Store) DeleteBallotKeys(ctx context.Context, since time.Time) error {
	return s.q(ctx).DeleteBallotKeysBefore(ctx, since)
}

// InsertBallotKey implements polls.BlindBox.
func (s *Store) InsertBallotKey(ctx context.Context, userID uuid.UUID, k chat.BallotKey, now, since time.Time) error {
	sealed, err := s.ballotKeys.Seal(ctx, k.ID, k.Private)
	if err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).DeleteBallotKeysBefore(ctx, since); err != nil {
			return err
		}
		return schema.Err(s.q(ctx).InsertBallotKey(ctx, gen.InsertBallotKeyParams{
			UserID: userID, ID: k.ID, PublicKey: k.Public, PrivateKey: sealed, CreatedAt: now,
		}))
	})
}

// AnonymousPollForUpdate implements polls.BlindBox.
func (s *Store) AnonymousPollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.SigningPoll, error) {
	r, err := s.q(ctx).SealedAnonymousPollForUpdate(ctx, messageID)
	if err != nil {
		return chat.SigningPoll{}, schema.Err(err)
	}
	p := chat.SigningPoll{SealedPoll: anonymousPoll(r.MessageID, r.Votes, r.ClosesAt, r.ClosedAt), Digest: r.Digest}
	if r.PrivateKey != nil {
		p.Private, err = s.ballotKeys.Open(ctx, r.KeyID, r.PrivateKey)
	}
	return p, err
}

// AnonymousPollOf implements polls.BlindBox.
func (s *Store) AnonymousPollOf(ctx context.Context, messageID uuid.UUID) (chat.BallotPoll, error) {
	r, err := s.q(ctx).SealedAnonymousPollOf(ctx, messageID)
	return chat.BallotPoll{ChannelID: r.ChannelID, PublicKey: r.PublicKey, Digest: r.Digest}, schema.Err(err)
}

// AnonymousPollForBallot implements polls.BlindBox.
func (s *Store) AnonymousPollForBallot(ctx context.Context, messageID uuid.UUID) (chat.SealedPoll, error) {
	r, err := s.q(ctx).SealedAnonymousPollForBallot(ctx, messageID)
	return anonymousPoll(r.MessageID, r.Votes, r.ClosesAt, r.ClosedAt), schema.Err(err)
}

// BallotTokenOf implements polls.BlindBox.
func (s *Store) BallotTokenOf(ctx context.Context, messageID, userID uuid.UUID) (chat.BallotToken, error) {
	r, err := s.q(ctx).BallotTokenOf(ctx, gen.BallotTokenOfParams{MessageID: messageID, UserID: userID})
	return chat.BallotToken(r), schema.Err(err)
}

// InsertBallotToken implements polls.BlindBox.
func (s *Store) InsertBallotToken(ctx context.Context, t chat.BallotToken) error {
	return schema.Err(s.q(ctx).InsertBallotToken(ctx, gen.InsertBallotTokenParams(t)))
}

// CastAnonymousBallot implements polls.BlindBox.
func (s *Store) CastAnonymousBallot(ctx context.Context, b chat.AnonymousBallot, changeable bool) (bool, error) {
	n, err := s.q(ctx).CastAnonymousBallot(ctx, gen.CastAnonymousBallotParams{
		MessageID: b.MessageID, Key: b.Key, Randomizer: b.Randomizer, Token: b.Token, Revision: b.Revision,
		Nonce: b.Nonce, Ciphertext: b.Ciphertext, Signature: b.Signature, Changeable: changeable,
	})
	if err != nil || n == 1 {
		return err == nil, schema.Err(err)
	}
	return s.q(ctx).SameAnonymousBallot(ctx, gen.SameAnonymousBallotParams{MessageID: b.MessageID, Key: b.Key, Revision: b.Revision, Signature: b.Signature})
}

// DueAnonymousPolls implements polls.BlindBox.
func (s *Store) DueAnonymousPolls(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).DueSealedAnonymousPolls(ctx, gen.DueSealedAnonymousPollsParams{Now: now, RowLimit: safecast.IntToInt32(limit)})
}

// CloseAnonymousPoll implements polls.BlindBox; the caller runs it in
// InTx, with the poll locked. Every row is written anew here, by its key:
// where it stood and which transaction wrote it would tell when it came.
func (s *Store) CloseAnonymousPoll(ctx context.Context, messageID uuid.UUID, at time.Time, fewest int) ([]uuid.UUID, error) {
	q := s.q(ctx)
	if err := q.CloseSealedAnonymousPoll(ctx, gen.CloseSealedAnonymousPollParams{MessageID: messageID, ClosedAt: at}); err != nil {
		return nil, err
	}
	tokens, err := q.TakeBallotTokens(ctx, messageID)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(tokens, func(a, b gen.ChatBallotToken) int { return a.UserID.Compare(b.UserID) })
	voters := make([]uuid.UUID, len(tokens))
	for i, t := range tokens {
		voters[i] = t.UserID
		if err := q.InsertBallotToken(ctx, gen.InsertBallotTokenParams(t)); err != nil {
			return nil, err
		}
	}
	ballots, err := q.TakeAnonymousBallots(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if len(ballots) < fewest {
		return voters, nil // taken, and not written again
	}
	slices.SortFunc(ballots, func(a, b gen.ChatAnonymousBallot) int { return bytes.Compare(a.Key, b.Key) })
	for _, b := range ballots {
		if _, err := s.CastAnonymousBallot(ctx, chat.AnonymousBallot(b), false); err != nil {
			return nil, err
		}
	}
	return voters, nil
}

// BallotTokensAfter implements polls.BlindBox.
func (s *Store) BallotTokensAfter(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.BallotToken, int, error) {
	erased, err := s.q(ctx).ErasedBallotTokens(ctx, messageID)
	if err != nil {
		return nil, 0, schema.Err(err)
	}
	rows, err := s.q(ctx).BallotTokensAfter(ctx, gen.BallotTokensAfterParams{MessageID: messageID, After: after, RowLimit: safecast.IntToInt32(min(limit, 1000))})
	out := make([]chat.BallotToken, len(rows))
	for i, r := range rows {
		out[i] = chat.BallotToken(r)
	}
	return out, int(erased), err
}

// AnonymousBallotsAfter implements polls.BlindBox.
func (s *Store) AnonymousBallotsAfter(ctx context.Context, messageID uuid.UUID, after []byte, limit int) ([]chat.AnonymousBallot, error) {
	if after == nil {
		after = []byte{}
	}
	rows, err := s.q(ctx).AnonymousBallotsAfter(ctx, gen.AnonymousBallotsAfterParams{
		MessageID: messageID, After: after, RowLimit: safecast.IntToInt32(min(limit, 1000)),
	})
	out := make([]chat.AnonymousBallot, len(rows))
	for i, r := range rows {
		out[i] = chat.AnonymousBallot(r)
	}
	return out, err
}

func anonymousPoll(id uuid.UUID, votes string, closesAt time.Time, closedAt *time.Time) chat.SealedPoll {
	return chat.SealedPoll{MessageID: id, Votes: chat.PollVotes(votes), Ballot: chat.BallotAnonymous, ClosesAt: &closesAt, ClosedAt: closedAt}
}
