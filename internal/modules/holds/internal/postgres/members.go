// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
)

// Members implements members.Store.
type Members struct{ base }

var _ members.Store = (*Members)(nil)

// NewMembers returns the kept membership history on pool.
func NewMembers(pool *pgxbackend.Pool) *Members { return &Members{newBase(pool, nil, nil)} }

// SaveChanges implements members.Store: in one transaction, each change
// once by its audit entry's id.
func (m *Members) SaveChanges(ctx context.Context, changes []members.Change) error {
	return m.inTx(ctx, func(ctx context.Context) error {
		for _, c := range changes {
			if err := m.q(ctx).SaveMemberChange(ctx, gen.SaveMemberChangeParams{
				AuditID: c.ID, ChannelID: c.ChannelID, UserID: c.UserID, Added: c.Added, At: c.At, ByID: idPtr(c.By),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Changes implements members.Store.
func (m *Members) Changes(ctx context.Context, channelID uuid.UUID) ([]members.Change, error) {
	rows, err := m.q(ctx).MemberChanges(ctx, channelID)
	out := make([]members.Change, len(rows))
	for i, r := range rows {
		out[i] = members.Change{ID: r.AuditID, ChannelID: r.ChannelID, UserID: r.UserID, Added: r.Added, At: r.At, By: maybe.Value(r.ByID)}
	}
	return out, err
}

// DropExcept implements members.Store; a nil keep drops every copy, as an
// empty one does.
func (m *Members) DropExcept(ctx context.Context, keep []uuid.UUID) (int, error) {
	if keep == nil {
		keep = []uuid.UUID{}
	}
	n, err := m.q(ctx).DropMemberChangesExcept(ctx, keep)
	return int(n), err
}
