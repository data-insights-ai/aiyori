// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// ListApiKeyScopes implements api.StrictServerInterface.
func (h *Handlers) ListApiKeyScopes(ctx context.Context, _ api.ListApiKeyScopesRequestObject) (api.ListApiKeyScopesResponseObject, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	offered := h.scopes.Offered()
	items := make([]api.ApiKeyScope, len(offered))
	for i, s := range offered {
		roles := make([]api.Role, len(s.Roles))
		for j, r := range s.Roles {
			roles[j] = api.Role(r)
		}
		items[i] = api.ApiKeyScope{Scope: s.Name, Description: s.Description, Area: s.Area,
			Level: api.ApiKeyScopeLevel(s.Level), Group: api.ApiKeyScopeGroup(s.Group), Roles: roles}
	}
	return api.ListApiKeyScopes200JSONResponse{Items: items}, nil
}

// ListMyApiKeys implements api.StrictServerInterface.
func (h *Handlers) ListMyApiKeys(ctx context.Context, _ api.ListMyApiKeysRequestObject) (api.ListMyApiKeysResponseObject, error) {
	keys, err := h.parts.Keys.MyAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.withClients(ctx, keys, toKeyList(keys))
	if err != nil {
		return nil, err
	}
	return api.ListMyApiKeys200JSONResponse(list), nil
}

// CreateMyApiKey implements api.StrictServerInterface.
func (h *Handlers) CreateMyApiKey(ctx context.Context, r api.CreateMyApiKeyRequestObject) (api.CreateMyApiKeyResponseObject, error) {
	issued, err := h.parts.Keys.CreateMyAPIKey(ctx, toNewKey(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateMyApiKey201JSONResponse(toIssued(issued)), nil
}

// RevokeMyApiKey implements api.StrictServerInterface.
func (h *Handlers) RevokeMyApiKey(ctx context.Context, r api.RevokeMyApiKeyRequestObject) (api.RevokeMyApiKeyResponseObject, error) {
	if err := h.parts.Keys.RevokeMyAPIKey(ctx, uuid.UUID(r.KeyId)); err != nil {
		return nil, err
	}
	return api.RevokeMyApiKey204Response{}, nil
}

// CreateServiceAccount implements api.StrictServerInterface.
func (h *Handlers) CreateServiceAccount(ctx context.Context, r api.CreateServiceAccountRequestObject) (api.CreateServiceAccountResponseObject, error) {
	account, err := h.parts.ServiceAccounts.CreateServiceAccount(ctx, serviceaccounts.NewServiceAccount{
		DisplayName: r.Body.DisplayName, Role: identity.Role(maybe.Value(r.Body.Role)), Personal: r.Body.Personal,
	})
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, account)
	if err != nil {
		return nil, err
	}
	return api.CreateServiceAccount201JSONResponse(out), nil
}

// ListMyServiceAccounts implements api.StrictServerInterface.
func (h *Handlers) ListMyServiceAccounts(ctx context.Context, _ api.ListMyServiceAccountsRequestObject) (api.ListMyServiceAccountsResponseObject, error) {
	accounts, err := h.parts.ServiceAccounts.MyServiceAccounts(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.users(ctx, accounts...)
	if err != nil {
		return nil, err
	}
	return api.ListMyServiceAccounts200JSONResponse(api.UserList{Items: items}), nil
}

// DisableMyServiceAccount implements api.StrictServerInterface.
func (h *Handlers) DisableMyServiceAccount(
	ctx context.Context, r api.DisableMyServiceAccountRequestObject,
) (api.DisableMyServiceAccountResponseObject, error) {
	account, err := h.parts.ServiceAccounts.DisableMyServiceAccount(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, account)
	if err != nil {
		return nil, err
	}
	return api.DisableMyServiceAccount200JSONResponse(out), nil
}

// ListServiceAccountApiKeys implements api.StrictServerInterface.
func (h *Handlers) ListServiceAccountApiKeys(
	ctx context.Context, r api.ListServiceAccountApiKeysRequestObject,
) (api.ListServiceAccountApiKeysResponseObject, error) {
	keys, err := h.parts.ServiceAccounts.ServiceAccountKeys(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	list, err := h.withClients(ctx, keys, toKeyList(keys))
	if err != nil {
		return nil, err
	}
	return api.ListServiceAccountApiKeys200JSONResponse(list), nil
}

// CreateServiceAccountApiKey implements api.StrictServerInterface.
func (h *Handlers) CreateServiceAccountApiKey(
	ctx context.Context, r api.CreateServiceAccountApiKeyRequestObject,
) (api.CreateServiceAccountApiKeyResponseObject, error) {
	issued, err := h.parts.ServiceAccounts.CreateServiceAccountKey(ctx, uuid.UUID(r.UserId), toNewKey(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateServiceAccountApiKey201JSONResponse(toIssued(issued)), nil
}

// RevokeServiceAccountApiKey implements api.StrictServerInterface.
func (h *Handlers) RevokeServiceAccountApiKey(
	ctx context.Context, r api.RevokeServiceAccountApiKeyRequestObject,
) (api.RevokeServiceAccountApiKeyResponseObject, error) {
	if err := h.parts.ServiceAccounts.RevokeServiceAccountKey(ctx, uuid.UUID(r.UserId), uuid.UUID(r.KeyId)); err != nil {
		return nil, err
	}
	return api.RevokeServiceAccountApiKey204Response{}, nil
}

func toNewKey(b *api.ApiKeyRequest) identity.NewAPIKey {
	key := identity.NewAPIKey{Name: b.Name, Scopes: b.Scopes, ExpiresAt: b.ExpiresAt}
	if b.Channels != nil {
		key.Channels = make([]uuid.UUID, len(*b.Channels))
		for i, id := range *b.Channels {
			key.Channels[i] = uuid.UUID(id)
		}
	}
	return key
}

func toKey(k identity.APIKey) api.ApiKey {
	key := api.ApiKey{
		Id: types.UUID(k.ID), Name: k.Name, Prefix: identity.APIKeyPrefix + "_" + k.ID.String()[:8], Scopes: k.Scopes,
		CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt,
	}
	if k.Channels != nil {
		channels := make([]types.UUID, len(k.Channels))
		for i, id := range k.Channels {
			channels[i] = types.UUID(id)
		}
		key.Channels = &channels
	}
	return key
}

func toKeyList(keys []identity.APIKey) api.ApiKeyList {
	items := make([]api.ApiKey, len(keys))
	for i, k := range keys {
		items[i] = toKey(k)
	}
	return api.ApiKeyList{Items: items}
}

func toIssued(i identity.IssuedAPIKey) api.IssuedApiKey {
	return api.IssuedApiKey{Key: toKey(i.Key), Token: i.Token}
}
