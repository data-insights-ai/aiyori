// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// GetChannelWorkflowLimits implements api.WorkflowsOperations.
func (h *Handlers) GetChannelWorkflowLimits(
	ctx context.Context, r api.GetChannelWorkflowLimitsRequestObject,
) (api.GetChannelWorkflowLimitsResponseObject, error) {
	v, err := h.service.ChannelLimits(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.GetChannelWorkflowLimits200JSONResponse(toChannelLimits(v)), nil
}

// SetChannelWorkflowLimits implements api.WorkflowsOperations.
func (h *Handlers) SetChannelWorkflowLimits(
	ctx context.Context, r api.SetChannelWorkflowLimitsRequestObject,
) (api.SetChannelWorkflowLimitsResponseObject, error) {
	b := r.Body
	l := b.Limits
	in := workflows.ChannelLimits{
		ChannelID: uuid.UUID(r.ChannelId), Version: b.Version,
		Values: workflows.ChannelValues{
			WorkflowsPerChannel: l.WorkflowsPerChannel, RunsPerHour: l.RunsPerHour, RunsAtOnce: l.RunsAtOnce,
			FailuresBeforePause: l.FailuresBeforePause, RunDepth: l.RunDepth, StepsPerDefinition: l.StepsPerDefinition,
			BranchesPerParallel: l.BranchesPerParallel, MinIntervalMinutes: l.MinIntervalMinutes, DataPerRun: l.DataPerRun,
		},
	}
	if b.RetentionDays != nil {
		in.RetentionDays = *b.RetentionDays
	}
	v, err := h.service.SetChannelLimits(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.SetChannelWorkflowLimits200JSONResponse(toChannelLimits(v)), nil
}

func toChannelLimits(v workflows.ChannelLimitsView) api.ChannelWorkflowLimits {
	c := v.Values
	out := api.ChannelWorkflowLimits{
		ChannelId: types.UUID(v.ChannelID), Version: v.Version,
		Limits: api.WorkflowChannelLimitValues{
			WorkflowsPerChannel: c.WorkflowsPerChannel, RunsPerHour: c.RunsPerHour, RunsAtOnce: c.RunsAtOnce,
			FailuresBeforePause: c.FailuresBeforePause, RunDepth: c.RunDepth, StepsPerDefinition: c.StepsPerDefinition,
			BranchesPerParallel: c.BranchesPerParallel, MinIntervalMinutes: c.MinIntervalMinutes, DataPerRun: c.DataPerRun,
		},
		Workspace: toLimits(v.Workspace), WorkspaceRetentionDays: v.WorkspaceRetentionDays, Effective: toLimits(v.Effective),
		Manageable: v.Manageable, UpdatedBy: optionalID(v.UpdatedBy),
	}
	if v.RetentionDays > 0 {
		out.RetentionDays = new(v.RetentionDays)
	}
	if !v.UpdatedAt.IsZero() {
		out.UpdatedAt = new(v.UpdatedAt.UTC().Truncate(time.Microsecond))
	}
	return out
}
