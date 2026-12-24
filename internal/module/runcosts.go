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

// Trust is the organization's trust policy (Provides.Trust,
// docs/explanation/trust-rules.md) for a module that acts for a person in
// runs nobody waits on.
type Trust interface {
	// StandingYes reports whether a person's standing yes may let a tool of
	// group (AssistantTool.Group) write in such a run and reach the mail
	// addresses recipients. It checks no caller.
	StandingYes(ctx context.Context, group string, recipients []string) (bool, error)
}
