// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// CreateAgent implements api.InvocationsOperations.
func (h *Handlers) CreateAgent(ctx context.Context, r api.CreateAgentRequestObject) (api.CreateAgentResponseObject, error) {
	a, err := h.one.Create(ctx, *r.Body)
	if err != nil {
		return nil, err
	}
	return api.CreateAgent201JSONResponse(toAgent(a)), nil
}

// GetAgent implements api.InvocationsOperations.
func (h *Handlers) GetAgent(ctx context.Context, r api.GetAgentRequestObject) (api.GetAgentResponseObject, error) {
	a, err := h.one.Get(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, err
	}
	return api.GetAgent200JSONResponse(toAgent(a)), nil
}

// UpdateAgent implements api.InvocationsOperations.
func (h *Handlers) UpdateAgent(ctx context.Context, r api.UpdateAgentRequestObject) (api.UpdateAgentResponseObject, error) {
	a, err := h.one.Change(ctx, uuid.UUID(r.AgentId), *r.Body)
	if err != nil {
		return nil, err
	}
	return api.UpdateAgent200JSONResponse(toAgent(a)), nil
}

// DisableAgent implements api.InvocationsOperations.
func (h *Handlers) DisableAgent(ctx context.Context, r api.DisableAgentRequestObject) (api.DisableAgentResponseObject, error) {
	a, err := h.one.SetDisabled(ctx, uuid.UUID(r.AgentId), true)
	if err != nil {
		return nil, err
	}
	return api.DisableAgent200JSONResponse(toAgent(a)), nil
}

// EnableAgent implements api.InvocationsOperations.
func (h *Handlers) EnableAgent(ctx context.Context, r api.EnableAgentRequestObject) (api.EnableAgentResponseObject, error) {
	a, err := h.one.SetDisabled(ctx, uuid.UUID(r.AgentId), false)
	if err != nil {
		return nil, err
	}
	return api.EnableAgent200JSONResponse(toAgent(a)), nil
}

// GetAgentCapabilities implements api.InvocationsOperations.
func (h *Handlers) GetAgentCapabilities(
	ctx context.Context, r api.GetAgentCapabilitiesRequestObject,
) (api.GetAgentCapabilitiesResponseObject, error) {
	var channel uuid.UUID
	if r.Params.ChannelId != nil {
		channel = uuid.UUID(*r.Params.ChannelId)
	}
	c, err := h.one.Capabilities(ctx, uuid.UUID(r.AgentId), channel)
	if err != nil {
		return nil, err
	}
	return api.GetAgentCapabilities200JSONResponse(c), nil
}
