// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	pgrecords "github.com/data-insights-ai/aiyori/internal/chat/postgres/records"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertPoll implements chat.Store; the caller runs it in InTx.
func (s *Store) InsertPoll(ctx context.Context, p chat.Poll) error {
	err := s.q(ctx).InsertPoll(ctx, gen.InsertPollParams{
		MessageID: p.MessageID, Multiple: p.Multiple, Votes: string(p.Votes), Ballot: string(p.Ballot),
		ClosesAt: p.ClosesAt, RemindAt: p.RemindAt, RecordsDecision: p.RecordsDecision,
	})
	if err != nil || !p.Anonymous() {
		return schema.Err(err)
	}
	// Its secret comes with the first vote, in the api, which
	// holds SECRETS_KEK; an assistant posts a poll from the work role.
	return s.q(ctx).InsertAnonymousPoll(ctx, p.MessageID)
}

// AnonymousTallies implements chat.Store.
func (s *Store) AnonymousTallies(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.Tally, error) {
	q := s.q(ctx)
	rows, err := q.SealedPollTallies(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Tally, len(ids))
	for _, r := range rows {
		counts, err := schema.ClosedCounts(pgtype.Int4{Int32: r.Voters, Valid: true}, r.Counts)
		if err != nil {
			return nil, err
		}
		out[r.MessageID] = chat.Tally{Voters: int(r.Voters), CountsShown: counts != nil, Counts: counts}
	}
	// Only a person votes on an anonymous poll, and only the api, which
	// holds SECRETS_KEK, finds whether the caller did: the work role
	// answers for assistants and reads no voters.
	if !s.voterKeys.Held() || caller == (uuid.UUID{}) {
		return out, nil
	}
	voted, err := s.votedOn(ctx, ids, caller)
	if err != nil {
		return nil, err
	}
	for _, id := range voted {
		t := out[id]
		t.Voted = true
		out[id] = t
	}
	return out, nil
}

// votedOn lists the anonymous polls among ids caller voted on: of a
// closed one as closing wrote its voters, of an open one by the caller's
// key among its votes.
func (s *Store) votedOn(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) ([]uuid.UUID, error) {
	q := s.q(ctx)
	closed, err := q.PollsVotedOn(ctx, gen.PollsVotedOnParams{Ids: ids, Caller: caller})
	if err != nil {
		return nil, err
	}
	rows, err := q.PollSecrets(ctx, ids)
	if err != nil {
		return nil, err
	}
	open := make([]pgrecords.SealedPoll, len(rows))
	for i, r := range rows {
		open[i] = pgrecords.SealedPoll{MessageID: r.MessageID, Secret: r.Secret}
	}
	marked, err := s.MarkedBy(ctx, caller, open)
	return append(closed, marked...), err
}

// AnonymousPollHasVotes implements chat.Store.
func (s *Store) AnonymousPollHasVotes(ctx context.Context, messageID uuid.UUID) (bool, error) {
	return s.q(ctx).AnonymousPollHasVotes(ctx, messageID)
}

// CountChoice implements polls.BallotBox.
func (s *Store) CountChoice(ctx context.Context, messageID uuid.UUID, selected []string) error {
	return s.q(ctx).CountPollChoice(ctx, gen.CountPollChoiceParams{MessageID: messageID, Selected: selected})
}

// FileVote implements polls.BallotBox: the vote under the voter's key,
// the poll's secret made at its first vote.
func (s *Store) FileVote(ctx context.Context, messageID, userID uuid.UUID, selected []string, replace bool) (bool, error) {
	q := s.q(ctx)
	p, err := q.LockPollSecret(ctx, messageID)
	switch {
	case err != nil:
		return false, schema.Err(err)
	case p.Closed:
		return false, fmt.Errorf("%w: the poll closed", chat.ErrConflict)
	case p.Secret == nil:
		if p.Secret, err = s.voterKeys.NewSecret(ctx, messageID); err != nil {
			return false, err
		}
		if err := q.SetPollSecret(ctx, gen.SetPollSecretParams{Secret: p.Secret, MessageID: messageID}); err != nil {
			return false, err
		}
	}
	key, err := s.voterKeys.Key(ctx, messageID, p.Secret, userID)
	if err != nil {
		return false, err
	}
	n, err := q.FilePollVote(ctx, gen.FilePollVoteParams{MessageID: messageID, VoterKey: key, Selected: selected})
	if err != nil || n == 1 || !replace {
		return n == 1, err
	}
	return false, q.ReplacePollChoice(ctx, gen.ReplacePollChoiceParams{MessageID: messageID, VoterKey: key, Selected: selected})
}

// OpenAnonymousPolls implements polls.Store.
func (s *Store) OpenAnonymousPolls(ctx context.Context, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).OpenAnonymousPolls(ctx, safecast.IntToInt32(limit))
}

// PollsOf implements chat.Store.
func (s *Store) PollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.Poll, error) {
	rows, err := s.q(ctx).PollsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Poll, len(rows))
	for _, r := range rows {
		out[r.MessageID] = toPoll(r)
	}
	return out, nil
}

// PollCounts implements chat.Store.
func (s *Store) PollCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]map[string]int, error) {
	rows, err := s.q(ctx).PollCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]map[string]int{}
	for _, r := range rows {
		if out[r.MessageID] == nil {
			out[r.MessageID] = map[string]int{}
		}
		out[r.MessageID][r.Value] = int(r.Votes)
	}
	return out, nil
}

// PollForUpdate implements polls.Store.
func (s *Store) PollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Poll, error) {
	row, err := s.q(ctx).PollForUpdate(ctx, messageID)
	if err != nil {
		return chat.Poll{}, schema.Err(err)
	}
	return toPoll(row), nil
}

// MarkPollClosed implements polls.Store.
func (s *Store) MarkPollClosed(ctx context.Context, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkPollClosed(ctx, gen.MarkPollClosedParams{MessageID: messageID, ClosedAt: &at})
}

// MarkPollReminded implements polls.Store.
func (s *Store) MarkPollReminded(ctx context.Context, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkPollReminded(ctx, gen.MarkPollRemindedParams{MessageID: messageID, RemindedAt: &at})
}

// DuePolls implements polls.Store.
func (s *Store) DuePolls(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).DuePolls(ctx, gen.DuePollsParams{Now: now, RowLimit: safecast.IntToInt32(limit)})
}

// PollsClosedAsForms implements polls.Store.
func (s *Store) PollsClosedAsForms(ctx context.Context, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).PollsClosedAsForms(ctx, safecast.IntToInt32(limit))
}

// PollAbstainers implements polls.Store. On an open anonymous poll, whose
// rows name no voter, those whose key is among its votes are taken out
// here, in the api.
func (s *Store) PollAbstainers(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	q := s.q(ctx)
	members, err := q.PollAbstainers(ctx, messageID)
	if err != nil {
		return nil, err
	}
	p, err := q.PollSecret(ctx, messageID)
	switch {
	case errors.Is(err, pgx.ErrNoRows): // no anonymous poll
		return members, nil
	case err != nil:
		return nil, err
	}
	voters, _, err := s.VoterIDs(ctx, messageID, p.Secret)
	return slices.DeleteFunc(members, func(id uuid.UUID) bool { return slices.Contains(voters, id) }), err
}

// ReplaceInteractionAnswer implements forms.Store; the caller runs it in
// InTx.
func (s *Store) ReplaceInteractionAnswer(ctx context.Context, a chat.InteractionAnswer, keep bool) error {
	if keep {
		err := s.q(ctx).WithholdReplacedAnswer(ctx, gen.WithholdReplacedAnswerParams{ReplacedAt: a.AnsweredAt, MessageID: a.MessageID, UserID: a.UserID})
		if err != nil {
			return err
		}
	}
	if err := s.q(ctx).DeleteInteractionAnswer(ctx, gen.DeleteInteractionAnswerParams{MessageID: a.MessageID, UserID: a.UserID}); err != nil {
		return err
	}
	// The row for the person is gone and locked by the delete until the
	// commit, so the insert adds it.
	_, err := s.InsertInteractionAnswer(ctx, a)
	return err
}

func toPoll(r gen.ChatPoll) chat.Poll {
	return chat.Poll{
		MessageID: r.MessageID, Multiple: r.Multiple, Votes: chat.PollVotes(r.Votes), Ballot: chat.PollBallot(r.Ballot),
		ClosesAt: r.ClosesAt, RemindAt: r.RemindAt, RecordsDecision: r.RecordsDecision, RemindedAt: r.RemindedAt, ClosedAt: r.ClosedAt,
	}
}
