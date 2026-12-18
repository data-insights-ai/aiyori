// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// InsertSealedPoll implements chat.Store.
func (s *Store) InsertSealedPoll(_ context.Context, p chat.SealedPoll) error {
	defer s.lock()()
	s.data.sealedPolls[p.MessageID] = p
	return nil
}

// SealedPollsOf implements chat.Store.
func (s *Store) SealedPollsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.SealedPoll, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.SealedPoll{}
	for _, id := range ids {
		if p, ok := s.data.sealedPolls[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

// BallotCounts implements chat.Store.
func (s *Store) BallotCounts(_ context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.BallotCount, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.BallotCount{}
	for _, b := range s.data.ballots {
		if slices.Contains(ids, b.MessageID) {
			n := out[b.MessageID]
			n.Voters++
			n.Voted = n.Voted || b.UserID == caller
			out[b.MessageID] = n
		}
	}
	return out, nil
}

// DeleteSealedPoll implements chat.Store.
func (s *Store) DeleteSealedPoll(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.sealedPolls, messageID)
	s.data.ballots = slices.DeleteFunc(s.data.ballots, func(b chat.SealedBallot) bool { return b.MessageID == messageID })
	return nil
}

// SealedPollForUpdate implements polls.Store.
func (s *Store) SealedPollForUpdate(_ context.Context, messageID uuid.UUID) (chat.SealedPoll, error) {
	defer s.lock()()
	p, ok := s.data.sealedPolls[messageID]
	if !ok {
		return chat.SealedPoll{}, chat.ErrNotFound
	}
	return p, nil
}

// CastSealedBallot implements polls.Store.
func (s *Store) CastSealedBallot(_ context.Context, b chat.SealedBallot, replace, keep bool) (bool, error) {
	defer s.lock()()
	n := slices.IndexFunc(s.data.ballots, func(x chat.SealedBallot) bool { return x.MessageID == b.MessageID && x.UserID == b.UserID })
	switch {
	case n < 0:
		s.data.ballots = append(s.data.ballots, b)
		return true, nil
	case !replace:
		return false, nil
	}
	if keep {
		old := s.data.ballots[n]
		old.ReplacedAt, old.Kept = b.CastAt, true
		s.data.kept.ballots = append(s.data.kept.ballots, old)
	}
	s.data.ballots[n] = b
	return true, nil
}

// MarkSealedPollClosed implements polls.Store.
func (s *Store) MarkSealedPollClosed(_ context.Context, messageID uuid.UUID, at time.Time) error {
	defer s.lock()()
	p, ok := s.data.sealedPolls[messageID]
	if !ok {
		return chat.ErrNotFound
	}
	if p.ClosedAt == nil {
		p.ClosedAt = &at
		s.data.sealedPolls[messageID] = p
	}
	return nil
}

// SealedBallotsAfter implements polls.Store.
func (s *Store) SealedBallotsAfter(_ context.Context, messageID, after uuid.UUID, limit int) ([]chat.SealedBallot, error) {
	defer s.lock()()
	return byVoterAfter(s.data.ballots, func(b chat.SealedBallot) (uuid.UUID, uuid.UUID) { return b.MessageID, b.UserID },
		messageID, after, limit), nil
}

// SealedBallotsOfMessages implements chat.Store.
func (s *Store) SealedBallotsOfMessages(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error) {
	defer s.lock()()
	return byMessage(s.data.ballots, ids, ballotKey), nil
}

func ballotKey(b chat.SealedBallot) (uuid.UUID, time.Time, uuid.UUID) {
	return b.MessageID, b.CastAt, b.UserID
}

// keepBallots moves the ballots of live that match into kept, marked as
// only a hold keeps them; the caller holds the lock.
func keepBallots(live, kept *[]chat.SealedBallot, match func(chat.SealedBallot) bool) {
	for _, b := range *live {
		if match(b) {
			b.Kept = true
			*kept = append(*kept, b)
		}
	}
	*live = slices.DeleteFunc(*live, match)
}
