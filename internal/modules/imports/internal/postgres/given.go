// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres/gen"
)

// GivenTo implements imports.Store.
func (s *Store) GivenTo(ctx context.Context, messageID uuid.UUID) ([]imports.Given, error) {
	rows, err := s.q(ctx).Given(ctx, messageID)
	if err != nil {
		return nil, err
	}
	out := make([]imports.Given, len(rows))
	for i, r := range rows {
		out[i] = imports.Given{MessageID: r.MessageID, UserID: r.UserID, What: r.What, RunID: r.RunID}
	}
	return out, nil
}

// PutGiven implements imports.Store.
func (s *Store) PutGiven(ctx context.Context, given []imports.Given) error {
	if len(given) == 0 {
		return nil
	}
	var p gen.PutGivenParams
	for _, g := range given {
		p.MessageIds, p.UserIds = append(p.MessageIds, g.MessageID), append(p.UserIds, g.UserID)
		p.Whats, p.RunIds = append(p.Whats, g.What), append(p.RunIds, g.RunID)
	}
	return s.q(ctx).PutGiven(ctx, p)
}

// ForgetGiven implements imports.Store.
func (s *Store) ForgetGiven(ctx context.Context, messageIDs []uuid.UUID) error {
	return s.q(ctx).ForgetGiven(ctx, messageIDs)
}

// GivenMessages implements imports.Store.
func (s *Store) GivenMessages(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).GivenMessages(ctx, gen.GivenMessagesParams{MessageID: after, Limit: safecast.IntToInt32(min(limit, 10000))})
}
