// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ListMyPasskeys implements api.StrictServerInterface.
func (h *Handlers) ListMyPasskeys(ctx context.Context, _ api.ListMyPasskeysRequestObject) (api.ListMyPasskeysResponseObject, error) {
	passkeys, err := h.parts.Passkeys.Mine(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListMyPasskeys200JSONResponse(toPasskeys(passkeys)), nil
}

// RemoveMyPasskey implements api.StrictServerInterface.
func (h *Handlers) RemoveMyPasskey(ctx context.Context, r api.RemoveMyPasskeyRequestObject) (api.RemoveMyPasskeyResponseObject, error) {
	if err := h.parts.Passkeys.RemoveMine(ctx, uuid.UUID(r.PasskeyId)); err != nil {
		return nil, err
	}
	return api.RemoveMyPasskey204Response{}, nil
}

// ListUserPasskeys implements api.StrictServerInterface.
func (h *Handlers) ListUserPasskeys(ctx context.Context, r api.ListUserPasskeysRequestObject) (api.ListUserPasskeysResponseObject, error) {
	passkeys, err := h.parts.Passkeys.Of(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.ListUserPasskeys200JSONResponse(toPasskeys(passkeys)), nil
}

// RemoveUserPasskey implements api.StrictServerInterface.
func (h *Handlers) RemoveUserPasskey(ctx context.Context, r api.RemoveUserPasskeyRequestObject) (api.RemoveUserPasskeyResponseObject, error) {
	if err := h.parts.Passkeys.Remove(ctx, uuid.UUID(r.UserId), uuid.UUID(r.PasskeyId)); err != nil {
		return nil, err
	}
	return api.RemoveUserPasskey204Response{}, nil
}

func toPasskeys(in []identity.Passkey) api.PasskeyList {
	items := make([]api.Passkey, len(in))
	for i, p := range in {
		items[i] = api.Passkey{Id: types.UUID(p.ID), Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
	}
	return api.PasskeyList{Items: items}
}
