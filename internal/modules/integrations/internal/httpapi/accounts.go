// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// GetAgentWebhook implements api.StrictServerInterface.
func (h *Handlers) GetAgentWebhook(
	ctx context.Context, r api.GetAgentWebhookRequestObject,
) (api.GetAgentWebhookResponseObject, error) {
	i, err := h.webhooks.AccountWebhook(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.GetAgentWebhook200JSONResponse(toAccountWebhook(i)), nil
}

// SetAgentWebhook implements api.StrictServerInterface.
func (h *Handlers) SetAgentWebhook(
	ctx context.Context, r api.SetAgentWebhookRequestObject,
) (api.SetAgentWebhookResponseObject, error) {
	issued, created, err := h.webhooks.SetAccountWebhook(ctx, uuid.UUID(r.AgentId), r.Body.Url, r.Body.BearerToken)
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	if created {
		return api.SetAgentWebhook201JSONResponse(toIssuedAccountWebhook(issued)), nil
	}
	return api.SetAgentWebhook200JSONResponse(toAccountWebhook(issued.Integration)), nil
}

// DeleteAgentWebhook implements api.StrictServerInterface.
func (h *Handlers) DeleteAgentWebhook(
	ctx context.Context, r api.DeleteAgentWebhookRequestObject,
) (api.DeleteAgentWebhookResponseObject, error) {
	if err := h.webhooks.DeleteAccountWebhook(ctx, uuid.UUID(r.AgentId)); err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.DeleteAgentWebhook204Response{}, nil
}

// RotateAgentWebhookSecret implements api.StrictServerInterface.
func (h *Handlers) RotateAgentWebhookSecret(
	ctx context.Context, r api.RotateAgentWebhookSecretRequestObject,
) (api.RotateAgentWebhookSecretResponseObject, error) {
	issued, err := h.webhooks.RotateAccountWebhookSecret(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.RotateAgentWebhookSecret200JSONResponse(toIssuedAccountWebhook(issued)), nil
}

// ListAgentWebhookDeliveries implements api.StrictServerInterface.
func (h *Handlers) ListAgentWebhookDeliveries(
	ctx context.Context, r api.ListAgentWebhookDeliveriesRequestObject,
) (api.ListAgentWebhookDeliveriesResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, integrations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.webhooks.AccountWebhookDeliveries(ctx, uuid.UUID(r.AgentId), before, limit(r.Params.Limit))
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.ListAgentWebhookDeliveries200JSONResponse(toDeliveries(page)), nil
}

func toAccountWebhook(i integrations.Integration) api.AccountWebhook {
	return api.AccountWebhook{
		Id: types.UUID(i.ID), AccountId: types.UUID(i.AccountID), Url: i.URL, Privileged: i.Privileged, BearerTokenSet: i.Bearer != nil,
		CreatedBy: types.UUID(i.CreatedBy), CreatedAt: i.CreatedAt,
	}
}

func toIssuedAccountWebhook(i integrations.Issued) api.IssuedAccountWebhook {
	w := toAccountWebhook(i.Integration)
	return api.IssuedAccountWebhook{
		Id: w.Id, AccountId: w.AccountId, Url: w.Url, Privileged: w.Privileged, BearerTokenSet: w.BearerTokenSet, CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt,
		Secret: i.Secret,
	}
}

// external is err of an operation only an external agent has (ADR 0040):
// a hosted agent the caller manages is identity.ErrWrongRuntime instead
// of not found; anyone else's and any other error stay as they are.
func (h *Handlers) external(ctx context.Context, agentID types.UUID, err error) error {
	return identity.OrWrongRuntime(ctx, h.runtimes, uuid.UUID(agentID), identity.RuntimeExternal, err, integrations.ErrNotFound)
}
