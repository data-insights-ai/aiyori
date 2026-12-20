// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// busiestWorkflows is how many workflows RunUse names.
const busiestWorkflows = 10

// RunUse is what one workflow used in one channel of the limits on its
// runs: those it started in the hour before now (runsPerHour) and those
// not ended (runsAtOnce).
type RunUse struct {
	WorkflowID, ChannelID uuid.UUID
	Name                  string
	LastHour, Open        int
}

// RunUse is the workflows with the most runs started in the last hour,
// most first, for an admin beside the policy's limits.
func (s *Service) RunUse(ctx context.Context) ([]RunUse, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !p.ActsAsAdmin() {
		return nil, ErrForbidden
	}
	return s.p.Store.BusiestWorkflows(ctx, s.p.Now().Add(-time.Hour), busiestWorkflows)
}
