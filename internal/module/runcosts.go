// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"uuid"
)

// RunCosts is what the assistant runs of workflow runs cost
// (Provides.RunCosts): each workflow run's summed in US dollars, rho-llm's
// estimate; a workflow run without such a run is left out. It checks no
// caller: the workflows module shows it to a run's managers alone.
type RunCosts interface {
	WorkflowRunCosts(ctx context.Context, workflowRunIDs []uuid.UUID) (map[uuid.UUID]float64, error)
}
