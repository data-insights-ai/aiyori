// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// LockRules implements invocations.Store: transaction-level advisory
// locks, so they end with the invocation's or the revocation's
// transaction. Outside a transaction a lock would end with its statement
// and guard nothing.
func (s *Store) LockRules(ctx context.Context, l invocations.RuleLock) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("invocations/postgres: the rules' lock outside a transaction")
	}
	q := s.q(ctx)
	for _, k := range l.Keys() {
		lock := q.LockRulesShared
		if k.Exclusive {
			lock = q.LockRulesExclusive
		}
		if err := lock(ctx, k.Name); err != nil {
			return fmt.Errorf("lock the rules (%s): %w", k.Name, err)
		}
	}
	return nil
}
