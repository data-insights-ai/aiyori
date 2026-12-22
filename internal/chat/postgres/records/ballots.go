// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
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

// SealedBallotsOfMessages implements chat.Store.
func (s *Store) SealedBallotsOfMessages(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.SealedBallot, error) {
	rows, err := s.q(ctx).SealedBallotsOfMessages(ctx, ids)
	out := map[uuid.UUID][]chat.SealedBallot{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], schema.SealedBallot(r))
	}
	return out, err
}
