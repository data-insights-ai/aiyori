// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// GetServiceAccountWebhook implements api.StrictServerInterface.
func (h *Handlers) GetServiceAccountWebhook(
	ctx context.Context, r api.GetServiceAccountWebhookRequestObject,
) (api.GetServiceAccountWebhookResponseObject, error) {
	i, err := h.webhooks.AccountWebhook(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.GetServiceAccountWebhook200JSONResponse(toAccountWebhook(i)), nil
}

// SetServiceAccountWebhook implements api.StrictServerInterface.
func (h *Handlers) SetServiceAccountWebhook(
	ctx context.Context, r api.SetServiceAccountWebhookRequestObject,
) (api.SetServiceAccountWebhookResponseObject, error) {
	issued, created, err := h.webhooks.SetAccountWebhook(ctx, uuid.UUID(r.UserId), r.Body.Url, r.Body.BearerToken)
	if err != nil {
		return nil, err
	}
	if created {
		return api.SetServiceAccountWebhook201JSONResponse(toIssuedAccountWebhook(issued)), nil
	}
	return api.SetServiceAccountWebhook200JSONResponse(toAccountWebhook(issued.Integration)), nil
}

// DeleteServiceAccountWebhook implements api.StrictServerInterface.
func (h *Handlers) DeleteServiceAccountWebhook(
	ctx context.Context, r api.DeleteServiceAccountWebhookRequestObject,
) (api.DeleteServiceAccountWebhookResponseObject, error) {
	if err := h.webhooks.DeleteAccountWebhook(ctx, uuid.UUID(r.UserId)); err != nil {
		return nil, err
	}
	return api.DeleteServiceAccountWebhook204Response{}, nil
}

// RotateServiceAccountWebhookSecret implements api.StrictServerInterface.
func (h *Handlers) RotateServiceAccountWebhookSecret(
	ctx context.Context, r api.RotateServiceAccountWebhookSecretRequestObject,
) (api.RotateServiceAccountWebhookSecretResponseObject, error) {
	issued, err := h.webhooks.RotateAccountWebhookSecret(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.RotateServiceAccountWebhookSecret200JSONResponse(toIssuedAccountWebhook(issued)), nil
}

// ListServiceAccountWebhookDeliveries implements api.StrictServerInterface.
func (h *Handlers) ListServiceAccountWebhookDeliveries(
	ctx context.Context, r api.ListServiceAccountWebhookDeliveriesRequestObject,
) (api.ListServiceAccountWebhookDeliveriesResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, integrations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.webhooks.AccountWebhookDeliveries(ctx, uuid.UUID(r.UserId), before, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListServiceAccountWebhookDeliveries200JSONResponse(toDeliveries(page)), nil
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
