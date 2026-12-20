// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// GetAgentInvocationUse implements api.InvocationsOperations.
func (h *Handlers) GetAgentInvocationUse(ctx context.Context, _ api.GetAgentInvocationUseRequestObject) (api.GetAgentInvocationUseResponseObject, error) {
	u, err := h.s.UseOfCaps(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAgentInvocationUse200JSONResponse{
		InvocationsPerAskerPerHour: u.PerAsker, InvocationsPerChannelPerHour: u.PerChannel,
		Askers: hourly(u.Askers), Channels: hourly(u.Channels),
	}, nil
}

func hourly(used []invocations.CapUsed) []api.HourlyUse {
	out := make([]api.HourlyUse, len(used))
	for i, u := range used {
		out[i] = api.HourlyUse{Id: types.UUID(u.ID), Used: u.Used}
	}
	return out
}
