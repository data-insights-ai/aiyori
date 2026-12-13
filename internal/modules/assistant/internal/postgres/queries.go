// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
)

// Each store queries on ctx's transaction, else on the pool (rho-kit's
// Pool.Querier), so a store called inside a transaction joins it and
// never takes a second connection.

func (c changes) q(ctx context.Context) *gen.Queries { return gen.New(c.db.Querier(ctx)) }

func (s *Store) q(ctx context.Context) *gen.Queries          { return gen.New(s.db.Querier(ctx)) }
func (h *Hooks) q(ctx context.Context) *gen.Queries          { return gen.New(h.db.Querier(ctx)) }
func (s *Sandboxes) q(ctx context.Context) *gen.Queries      { return gen.New(s.db.Querier(ctx)) }
func (s *ScriptInputs) q(ctx context.Context) *gen.Queries   { return gen.New(s.db.Querier(ctx)) }
func (s *RunOutputs) q(ctx context.Context) *gen.Queries     { return gen.New(s.db.Querier(ctx)) }
func (s *Tasks) q(ctx context.Context) *gen.Queries          { return gen.New(s.db.Querier(ctx)) }
func (s *Summaries) q(ctx context.Context) *gen.Queries      { return gen.New(s.pool.Querier(ctx)) }
func (w *Workspaces) q(ctx context.Context) *gen.Queries     { return gen.New(w.pool.Querier(ctx)) }
func (b *Billing) q(ctx context.Context) *gen.Queries        { return b.changes.q(ctx) }
func (s *EventRules) q(ctx context.Context) *gen.Queries     { return s.changes.q(ctx) }
func (f *Feedback) q(ctx context.Context) *gen.Queries       { return f.changes.q(ctx) }
func (s *SkillProposals) q(ctx context.Context) *gen.Queries { return s.changes.q(ctx) }
func (s *Skills) q(ctx context.Context) *gen.Queries         { return s.changes.q(ctx) }

// txOf is ctx's transaction, which River's InsertTx takes; nil outside
// one, which River refuses.
func txOf(ctx context.Context) pgx.Tx {
	tx, _ := pgxbackend.TxFromContext(ctx)
	return tx
}
