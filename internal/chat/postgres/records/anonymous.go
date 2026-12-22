// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"bytes"
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// While an anonymous poll is open no row names a voter (docs/explanation/documents-and-polls.md): a vote
// is a row under HMAC-SHA256(secret, voter), the secret sealed under
// SECRETS_KEK. Who voted where is found only by deriving keys, which only
// the api, holding that key, does.

// SealedPoll is an open anonymous poll with votes and its sealed secret.
type SealedPoll struct {
	MessageID uuid.UUID
	Secret    []byte
}

// MarkedBy lists those of polls userID voted on: their key on each is
// among the poll's votes.
func (s *Store) MarkedBy(ctx context.Context, userID uuid.UUID, polls []SealedPoll) ([]uuid.UUID, error) {
	if len(polls) == 0 {
		return nil, nil
	}
	ids, keys := make([]uuid.UUID, len(polls)), make([][]byte, len(polls))
	for i, p := range polls {
		key, err := s.keys.Key(ctx, p.MessageID, p.Secret, userID)
		if err != nil {
			return nil, err
		}
		ids[i], keys[i] = p.MessageID, key
	}
	rows, err := s.q(ctx).MarkedPolls(ctx, gen.MarkedPollsParams{Ids: ids, VoterKeys: keys})
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, r := range rows {
		// Only the poll's own key counts: keys are per poll.
		if i := slices.Index(ids, r.MessageID); i >= 0 && bytes.Equal(keys[i], r.VoterKey) {
			out = append(out, r.MessageID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return slices.Compact(out), nil
}

// VoterIDs derives who voted on the open poll of messageID, whose secret
// is sealed: those who may have voted (its conversation's members, and
// those whose membership went while an anonymous poll there was open,
// chat.poll_leavers) whose key is among its votes. votes is how many
// votes it has, which counts one whose voter is none of those unnamed.
func (s *Store) VoterIDs(ctx context.Context, messageID uuid.UUID, sealed []byte) (voters []uuid.UUID, votes int, err error) {
	if sealed == nil {
		return nil, 0, nil
	}
	q := s.q(ctx)
	keys, err := q.PollKeys(ctx, messageID)
	if err != nil || len(keys) == 0 {
		return nil, 0, err
	}
	candidates, err := q.PollCandidates(ctx, messageID)
	if err != nil {
		return nil, 0, err
	}
	for _, id := range candidates {
		key, err := s.keys.Key(ctx, messageID, sealed, id)
		if err != nil {
			return nil, 0, err
		}
		if slices.ContainsFunc(keys, func(k []byte) bool { return bytes.Equal(k, key) }) {
			voters = append(voters, id)
		}
	}
	slices.SortFunc(voters, uuid.UUID.Compare)
	return voters, len(keys), nil
}

// eraseOpenVotes removes userID's votes on the open anonymous polls a
// hold does not cover: each choice joins its counters and its key goes,
// counted as erased. Every open poll with votes is locked first, so a
// closing waits for the whole erasure: which ones they voted on is known
// only by trying their key on each.
func (s *Store) eraseOpenVotes(ctx context.Context, userID uuid.UUID, h chat.Held) error {
	a, q := heldArgs(h), s.q(ctx)
	rows, err := q.LockOpenPollSecrets(ctx, gen.LockOpenPollSecretsParams{Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
	if err != nil {
		return err
	}
	for _, p := range rows {
		if p.Held {
			continue // the hold keeps the vote, which closing names
		}
		key, err := s.keys.Key(ctx, p.MessageID, p.Secret, userID)
		if err != nil {
			return err
		}
		if err := q.ErasePollVote(ctx, gen.ErasePollVoteParams{MessageID: p.MessageID, VoterKey: key}); err != nil {
			return err
		}
	}
	return nil
}
