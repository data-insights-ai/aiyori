// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// ListEmergencyAccounts implements api.StrictServerInterface.
func (h *Handlers) ListEmergencyAccounts(ctx context.Context, _ api.ListEmergencyAccountsRequestObject) (api.ListEmergencyAccountsResponseObject, error) {
	ids, err := h.parts.Emergency.List(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListEmergencyAccounts200JSONResponse{Items: toEmergency(ids).UserIds}, nil
}

// SetEmergencyAccounts implements api.StrictServerInterface.
func (h *Handlers) SetEmergencyAccounts(ctx context.Context, r api.SetEmergencyAccountsRequestObject) (api.SetEmergencyAccountsResponseObject, error) {
	ids := make([]uuid.UUID, len(r.Body.UserIds))
	for i, id := range r.Body.UserIds {
		ids[i] = uuid.UUID(id)
	}
	stored, err := h.parts.Emergency.Set(ctx, ids)
	if err != nil {
		return nil, err
	}
	return api.SetEmergencyAccounts200JSONResponse(toEmergency(stored)), nil
}

func toEmergency(ids []uuid.UUID) api.EmergencyAccounts {
	out := make([]types.UUID, len(ids))
	for i, id := range ids {
		out[i] = types.UUID(id)
	}
	return api.EmergencyAccounts{UserIds: out}
}

// GetSsoOnlyEffect implements api.StrictServerInterface.
func (h *Handlers) GetSsoOnlyEffect(ctx context.Context, _ api.GetSsoOnlyEffectRequestObject) (api.GetSsoOnlyEffectResponseObject, error) {
	e, err := h.parts.Emergency.Effect(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetSsoOnlyEffect200JSONResponse{Sessions: e.Sessions, Passkeys: e.Passkeys, Invitations: e.Invitations, UnlinkedMembers: e.UnlinkedMembers}, nil
}
