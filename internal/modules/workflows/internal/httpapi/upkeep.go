// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/upkeep"
)

// SetChannelUpkeep implements api.WorkflowsOperations.
func (h *Handlers) SetChannelUpkeep(ctx context.Context, r api.SetChannelUpkeepRequestObject) (api.SetChannelUpkeepResponseObject, error) {
	w, err := h.upkeep.Set(ctx, upkeep.Settings{
		ChannelID: uuid.UUID(r.ChannelId), AgentID: uuid.UUID(r.Body.AgentId),
		QuietMinutes: deref(r.Body.QuietMinutes), MinMessages: deref(r.Body.MinMessages), MaxWaitMinutes: deref(r.Body.MaxWaitMinutes),
	})
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	return api.SetChannelUpkeep200JSONResponse(out), err
}

// GetChannelDigest implements api.WorkflowsOperations.
func (h *Handlers) GetChannelDigest(ctx context.Context, r api.GetChannelDigestRequestObject) (api.GetChannelDigestResponseObject, error) {
	d, agent, found, err := h.upkeep.Digest(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	out := api.GetChannelDigest200JSONResponse{ChannelId: types.UUID(r.ChannelId), AgentId: optionalID(agent)}
	if found {
		out.Text, out.WrittenAt = &d.Text, new(d.WrittenAt.UTC().Truncate(time.Microsecond))
	}
	return out, nil
}
