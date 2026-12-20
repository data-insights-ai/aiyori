// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"slices"
	"time"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// GetWorkflowPolicy implements api.WorkflowsOperations.
func (h *Handlers) GetWorkflowPolicy(ctx context.Context, _ api.GetWorkflowPolicyRequestObject) (api.GetWorkflowPolicyResponseObject, error) {
	p, err := h.service.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetWorkflowPolicy200JSONResponse(h.toPolicy(p)), nil
}

// SetWorkflowPolicy implements api.WorkflowsOperations.
func (h *Handlers) SetWorkflowPolicy(ctx context.Context, r api.SetWorkflowPolicyRequestObject) (api.SetWorkflowPolicyResponseObject, error) {
	b := r.Body
	in := workflows.Policy{
		Version: b.Version, Creators: workflows.Creators(b.Creators), RetentionDays: b.RetentionDays, Limits: fromLimits(b.Limits),
	}
	in.PersonWorkflows = b.PersonWorkflows == nil || *b.PersonWorkflows
	in.WorkflowsPerPerson = workflows.DefaultWorkflowsPerPerson
	if b.WorkflowsPerPerson != nil {
		in.WorkflowsPerPerson = *b.WorkflowsPerPerson
	}
	if b.StepKinds != nil {
		in.StepKinds = slices.Clone(*b.StepKinds)
	}
	p, err := h.service.SetPolicy(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.SetWorkflowPolicy200JSONResponse(h.toPolicy(p)), nil
}

func (h *Handlers) toPolicy(p workflows.Policy) api.WorkflowPolicy {
	out := api.WorkflowPolicy{
		Version: p.Version, Creators: api.WorkflowCreators(p.Creators), Limits: toLimits(p.Limits),
		Ceilings: toLimits(h.service.Ceilings()), RetentionDays: p.RetentionDays, UpdatedBy: optionalID(p.UpdatedBy),
		PersonWorkflows: p.PersonWorkflows, WorkflowsPerPerson: p.WorkflowsPerPerson,
	}
	if p.StepKinds != nil {
		out.StepKinds = new(slices.Clone(p.StepKinds))
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = new(p.UpdatedAt.UTC().Truncate(time.Microsecond))
	}
	return out
}

func toLimits(l workflows.Limits) api.WorkflowLimits {
	return api.WorkflowLimits{
		WorkflowsPerChannel: l.WorkflowsPerChannel, RunsPerHour: l.RunsPerHour, RunsAtOnce: l.RunsAtOnce,
		FailuresBeforePause: l.FailuresBeforePause, RunDepth: l.RunDepth,
		StepsPerDefinition: l.StepsPerDefinition, BranchesPerParallel: l.BranchesPerParallel,
		MinIntervalMinutes: l.MinIntervalMinutes, DataPerRun: l.DataPerRun,
	}
}

func fromLimits(l api.WorkflowLimits) workflows.Limits {
	return workflows.Limits{
		WorkflowsPerChannel: l.WorkflowsPerChannel, RunsPerHour: l.RunsPerHour, RunsAtOnce: l.RunsAtOnce,
		FailuresBeforePause: l.FailuresBeforePause, RunDepth: l.RunDepth,
		StepsPerDefinition: l.StepsPerDefinition, BranchesPerParallel: l.BranchesPerParallel,
		MinIntervalMinutes: l.MinIntervalMinutes, DataPerRun: l.DataPerRun,
	}
}

// toAllowance is what a policy allows whoever writes a workflow, in
// validateWorkflow: no ceilings, and not who set it.
func toAllowance(a workflows.Allowance) api.WorkflowAllowance {
	out := api.WorkflowAllowance{Creators: api.WorkflowCreators(a.Creators), Limits: toLimits(a.Limits)}
	if a.StepKinds != nil {
		out.StepKinds = new(slices.Clone(a.StepKinds))
	}
	return out
}

// GetWorkflowRunUse implements api.WorkflowsOperations.
func (h *Handlers) GetWorkflowRunUse(ctx context.Context, _ api.GetWorkflowRunUseRequestObject) (api.GetWorkflowRunUseResponseObject, error) {
	use, err := h.service.RunUse(ctx)
	if err != nil {
		return nil, err
	}
	out := api.GetWorkflowRunUse200JSONResponse{Workflows: make([]api.WorkflowRunUseItem, len(use))}
	for i, u := range use {
		out.Workflows[i] = api.WorkflowRunUseItem{
			WorkflowId: types.UUID(u.WorkflowID), Name: u.Name, ChannelId: types.UUID(u.ChannelID), RunsLastHour: u.LastHour, RunsOpen: u.Open,
		}
	}
	return out, nil
}
