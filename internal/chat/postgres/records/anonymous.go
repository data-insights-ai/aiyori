// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// LockPollsVotedBy locks the anonymous polls userID voted on, as an
// erasure does before it changes them, so a closing of one waits for it
// and counts it whole; it returns those still open with their sealed
// secret. The caller runs it in InTx.
func (s *Store) LockPollsVotedBy(ctx context.Context, userID uuid.UUID) ([]gen.LockPollsVotedByRow, error) {
	return s.q(ctx).LockPollsVotedBy(ctx, userID)
}

// foldChoicesOf adds userID's filed choices on open anonymous polls to
// their counters and deletes them, so they still count and no key names
// them; the key needs the poll's secret, which only the api opens.
func (s *Store) foldChoicesOf(ctx context.Context, userID uuid.UUID) error {
	polls, err := s.LockPollsVotedBy(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range polls {
		if p.Secret == nil {
			continue // closed, or no changeable vote filed yet
		}
		key, err := s.keys.Key(ctx, p.MessageID, p.Secret, userID)
		if err != nil {
			return err
		}
		if err := s.q(ctx).FoldPollChoice(ctx, gen.FoldPollChoiceParams{MessageID: p.MessageID, VoterKey: key}); err != nil {
			return err
		}
	}
	return nil
}
