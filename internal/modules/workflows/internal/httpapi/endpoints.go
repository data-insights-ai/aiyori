// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// GetWorkflowEndpoints implements api.WorkflowsOperations.
func (h *Handlers) GetWorkflowEndpoints(ctx context.Context, r api.GetWorkflowEndpointsRequestObject) (api.GetWorkflowEndpointsResponseObject, error) {
	e, err := h.service.EndpointsOf(ctx, uuid.UUID(r.WorkflowId))
	if err != nil {
		return nil, err
	}
	return api.GetWorkflowEndpoints200JSONResponse(toEndpoints(e)), nil
}

// RotateWorkflowWebhookToken implements api.WorkflowsOperations.
func (h *Handlers) RotateWorkflowWebhookToken(
	ctx context.Context, r api.RotateWorkflowWebhookTokenRequestObject,
) (api.RotateWorkflowWebhookTokenResponseObject, error) {
	hook, err := h.service.IssueWebhookToken(ctx, uuid.UUID(r.WorkflowId))
	if err != nil {
		return nil, err
	}
	return api.RotateWorkflowWebhookToken200JSONResponse{Url: hook.URL, Token: hook.Token}, nil
}

// RotateWorkflowSigningSecret implements api.WorkflowsOperations.
func (h *Handlers) RotateWorkflowSigningSecret(
	ctx context.Context, r api.RotateWorkflowSigningSecretRequestObject,
) (api.RotateWorkflowSigningSecretResponseObject, error) {
	secret, err := h.service.RotateSigningSecret(ctx, uuid.UUID(r.WorkflowId))
	if err != nil {
		return nil, err
	}
	return api.RotateWorkflowSigningSecret200JSONResponse{SigningSecret: secret}, nil
}

// SetWorkflowBearerToken implements api.WorkflowsOperations.
func (h *Handlers) SetWorkflowBearerToken(
	ctx context.Context, r api.SetWorkflowBearerTokenRequestObject,
) (api.SetWorkflowBearerTokenResponseObject, error) {
	e, err := h.service.SetBearerToken(ctx, uuid.UUID(r.WorkflowId), r.Body.Url, r.Body.BearerToken)
	if err != nil {
		return nil, err
	}
	return api.SetWorkflowBearerToken200JSONResponse(toEndpoints(e)), nil
}

// ConfirmWorkflow implements api.WorkflowsOperations.
func (h *Handlers) ConfirmWorkflow(ctx context.Context, r api.ConfirmWorkflowRequestObject) (api.ConfirmWorkflowResponseObject, error) {
	var version *int
	if r.Body != nil {
		version = r.Body.Version
	}
	w, err := h.service.Confirm(ctx, uuid.UUID(r.WorkflowId), version)
	if err != nil {
		return nil, err
	}
	out, err := toWorkflow(w)
	return api.ConfirmWorkflow200JSONResponse(out), err
}

func toEndpoints(e workflows.Endpoints) api.WorkflowEndpoints {
	out := api.WorkflowEndpoints{Version: e.Version, Calls: make([]api.WorkflowCallUrl, len(e.Calls)), CallsConfirmed: e.Confirmed}
	out.Tools = make([]api.WorkflowConnectorTool, len(e.Tools))
	for i, t := range e.Tools {
		out.Tools[i] = api.WorkflowConnectorTool{ConnectorId: types.UUID(t.ConnectorID), Tool: t.Name}
	}
	for i, c := range e.Calls {
		out.Calls[i] = api.WorkflowCallUrl{Url: c.URL, BearerTokenSet: c.BearerSet}
	}
	if e.HookURL != "" {
		out.WebhookUrl = &e.HookURL
	}
	return out
}
