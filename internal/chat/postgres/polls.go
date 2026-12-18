// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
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
	var secret []byte
	if p.Changeable() {
		// Only a changeable poll files choices under a key; a final one
		// keeps none.
		secret = make([]byte, secretSize)
		rand.Read(secret)
	}
	return s.q(ctx).InsertAnonymousPoll(ctx, gen.InsertAnonymousPollParams{MessageID: p.MessageID, Secret: secret})
}

// secretSize is the bytes of an anonymous poll's secret: a key derived
// from it and a person is as hard to guess as a SHA-256 hash.
const secretSize = 32

// AnonymousTallies implements chat.Store.
func (s *Store) AnonymousTallies(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.Tally, error) {
	rows, err := s.q(ctx).AnonymousTallies(ctx, gen.AnonymousTalliesParams{Caller: caller, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]chat.Tally, len(rows))
	for _, r := range rows {
		counts, err := schema.ClosedCounts(r.Voters, r.Counts)
		if err != nil {
			return nil, err
		}
		out[r.MessageID] = chat.Tally{Voters: int(r.Voters.Int32), Voted: r.Voted, CountsShown: counts != nil, Counts: counts}
	}
	return out, nil
}

// AddVoter implements polls.Ballots.
func (s *Store) AddVoter(ctx context.Context, messageID, userID uuid.UUID) (bool, error) {
	n, err := s.q(ctx).AddPollVoter(ctx, gen.AddPollVoterParams{MessageID: messageID, UserID: userID})
	return n == 1, err
}

// CountChoice implements polls.Ballots.
func (s *Store) CountChoice(ctx context.Context, messageID uuid.UUID, selected []string) error {
	return s.q(ctx).CountPollChoice(ctx, gen.CountPollChoiceParams{MessageID: messageID, Selected: selected})
}

// FileChoice implements polls.Ballots.
func (s *Store) FileChoice(ctx context.Context, messageID, userID uuid.UUID, selected []string) error {
	n, err := s.q(ctx).FilePollChoice(ctx, gen.FilePollChoiceParams{UserID: userID, Selected: selected, MessageID: messageID})
	if err == nil && n == 0 {
		return fmt.Errorf("%w: the poll closed", chat.ErrConflict)
	}
	return err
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

// PollAbstainers implements polls.Store.
func (s *Store) PollAbstainers(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).PollAbstainers(ctx, messageID)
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
