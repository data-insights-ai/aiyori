// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat/records"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// expireBatch is how many runs one transaction empties, so the sweep
// holds no lock long.
const expireBatch = 500

// errNoHolds refuses an expiry when the holds cannot be read: what a
// hold keeps must never go.
var errNoHolds = errors.New("workflows: the legal holds are not wired; run data stays")

// Retain empties the data of runs that ended before their channel's
// retention, for the compliance sweep (ADR 0037, "Retention"): a run's
// data follows the retention of the channel it belongs to, or the
// policy's shorter period for workflows; its state,
// times and steps stay, and a legal hold keeps its data. Each expiry is
// worked a batch at a time until none is left.
func (s *Service) Retain(ctx context.Context, r module.Retention) (module.Removed, error) {
	out := module.Removed{}
	pol, err := s.p.Definitions.Effective(ctx)
	if err != nil {
		return out, err
	}
	expiries := r.Expiries
	if before := pol.RetainedBefore(r.Now); !before.IsZero() {
		// The workflows' own period, for every channel: the shorter of it
		// and the channel's empties a run's data.
		expiries = append(slices.Clone(expiries), records.Expiry{Before: before})
	}
	if len(expiries) == 0 {
		return out, nil
	}
	if s.p.Held == nil {
		return out, errNoHolds
	}
	for _, e := range expiries {
		for {
			n, err := s.p.Store.ExpireRunData(ctx, e, s.p.Held, expireBatch)
			out["workflowRunData"] += n
			if err != nil {
				return out, err
			}
			if n < expireBatch {
				break
			}
		}
	}
	return out, nil
}
