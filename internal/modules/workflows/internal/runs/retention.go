// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// expireBatch is how many runs one transaction empties, so the sweep
// holds no lock long.
const expireBatch = 500

// Retain empties the data of runs that ended before their channel's
// retention, for the compliance sweep (docs/explanation/workflows.md, "Retention"): a run's
// data follows the shortest of the retention of the channel it belongs
// to, the policy's period for workflows and the channel owners' period
// for them; its state, times and steps stay, and a legal hold keeps its
// data. Each expiry is worked a batch at a time until none is left.
func (s *Service) Retain(ctx context.Context, r module.Retention) (module.Removed, error) {
	out := module.Removed{}
	pol, err := s.p.Definitions.Effective(ctx)
	if err != nil {
		return out, err
	}
	own, err := s.p.Store.ChannelRetentions(ctx)
	if err != nil {
		return out, err
	}
	// Every period empties what ended before it, so together the
	// shortest one holds for each run.
	expiries := slices.Clone(r.Expiries)
	if before := pol.RetainedBefore(r.Now); !before.IsZero() {
		expiries = append(expiries, records.Expiry{Before: before})
	}
	for _, channelID := range slices.SortedFunc(maps.Keys(own), func(a, b uuid.UUID) int { return a.Compare(b) }) {
		expiries = append(expiries, records.Expiry{Channel: channelID, Before: r.Now.AddDate(0, 0, -own[channelID])})
	}
	if s.p.Held == nil {
		return out, workflows.ErrNoHolds
	}
	// The workflows deleted while a hold kept some of their runs go once
	// no hold keeps any (docs/explanation/legal-holds.md).
	for after := (uuid.UUID{}); ; {
		n, next, err := s.p.Store.PurgeDeleted(ctx, s.p.Held, after, expireBatch)
		out["deletedWorkflows"] += n
		if err != nil {
			return out, err
		}
		if next == (uuid.UUID{}) {
			break
		}
		after = next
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
