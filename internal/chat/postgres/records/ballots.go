// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"encoding/base64"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// What legal holds read of sealed polls' ballots (docs/explanation/documents-and-polls.md, "Polls,
// sealed"): the current ones and those that left the chat for the holds.

// heldBallotsOf lists the sealed ballots that left the chat for the holds,
// by message, oldest first.
func (s *Store) heldBallotsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error) {
	rows, err := s.q(ctx).HeldSealedBallotsOf(ctx, ids)
	out := map[uuid.UUID][]chat.SealedBallot{}
	for _, r := range rows {
		b := chat.SealedBallot{MessageID: r.MessageID, UserID: r.UserID, Ciphertext: r.Ciphertext, CastAt: r.CastAt, ReplacedAt: zeroIfNil(r.ReplacedAt), Kept: true}
		out[r.MessageID] = append(out[r.MessageID], b)
	}
	return out, err
}

// heldAnonymousBallots adds to out what a hold keeps of the anonymous
// sealed polls among ids once they closed: who took a token, and the
// ballots as ciphertext, which name nobody.
func (s *Store) heldAnonymousBallots(ctx context.Context, ids []uuid.UUID, out map[uuid.UUID]*records.AnonymousPoll) error {
	of := func(id uuid.UUID) *records.AnonymousPoll {
		if out[id] == nil {
			out[id] = &records.AnonymousPoll{}
		}
		return out[id]
	}
	tokens, err := s.q(ctx).HeldBallotTokens(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range tokens {
		p := of(r.MessageID)
		p.Voters = append(p.Voters, r.UserID)
	}
	ballots, err := s.q(ctx).HeldAnonymousBallots(ctx, ids)
	for _, r := range ballots {
		p := of(r.MessageID)
		p.Ballots = append(p.Ballots, base64.StdEncoding.EncodeToString(r.Ciphertext))
	}
	return err
}

// SealedBallotsOfMessages implements chat.Store.
func (s *Store) SealedBallotsOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error) {
	rows, err := s.q(ctx).SealedBallotsOfMessages(ctx, ids)
	out := map[uuid.UUID][]chat.SealedBallot{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], schema.SealedBallot(r))
	}
	return out, err
}
