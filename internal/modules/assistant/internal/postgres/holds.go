// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// errNoHolds is a removal without chat's answer on holds: it removes
// nothing rather than what a hold may keep (docs/explanation/legal-holds.md).
var errNoHolds = errors.New("assistant/postgres: no answer on legal holds")

// heldIn locks the holds in q's transaction (chat.HoldsLock, shared) and
// reads them by held, so a hold committed before a removal is seen and
// one after it waits; without held it refuses.
func heldIn(ctx context.Context, q *gen.Queries, held sandbox.Holds) (records.HeldScope, error) {
	if held == nil {
		return records.HeldScope{}, errNoHolds
	}
	if err := q.LockHolds(ctx); err != nil {
		return records.HeldScope{}, err
	}
	return held(ctx)
}
