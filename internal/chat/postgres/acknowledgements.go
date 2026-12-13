// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertAcknowledgement implements acknowledging.Store.
func (s *Store) InsertAcknowledgement(ctx context.Context, a chat.Acknowledgement) (bool, error) {
	n, err := s.q(ctx).InsertAcknowledgement(ctx, gen.InsertAcknowledgementParams{MessageID: a.MessageID, UserID: a.UserID, CreatedAt: a.At})
	return n > 0, schema.Err(err)
}

// DeleteAcknowledgement implements acknowledging.Store.
func (s *Store) DeleteAcknowledgement(ctx context.Context, messageID, userID uuid.UUID) (bool, error) {
	n, err := s.q(ctx).DeleteAcknowledgement(ctx, gen.DeleteAcknowledgementParams{MessageID: messageID, UserID: userID})
	return n > 0, err
}

// DeleteAcknowledgementsOfMessage implements chat.Store.
func (s *Store) DeleteAcknowledgementsOfMessage(ctx context.Context, messageID uuid.UUID) error {
	return s.q(ctx).DeleteAcknowledgementsOfMessage(ctx, messageID)
}

// AcknowledgementsOf implements chat.Store.
func (s *Store) AcknowledgementsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.Acknowledgement, error) {
	rows, err := s.q(ctx).AcknowledgementsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]chat.Acknowledgement{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], chat.Acknowledgement{MessageID: r.MessageID, UserID: r.UserID, At: r.CreatedAt})
	}
	return out, nil
}

// WithholdAcknowledgement implements acknowledging.Store.
func (s *Store) WithholdAcknowledgement(ctx context.Context, messageID, userID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).WithholdAcknowledgement(ctx, gen.WithholdAcknowledgementParams{MessageID: messageID, UserID: userID, WithdrawnAt: at})
	return n > 0, err
}
