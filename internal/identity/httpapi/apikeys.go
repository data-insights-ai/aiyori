// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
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

// ListAgentApiKeys implements api.StrictServerInterface.
func (h *Handlers) ListAgentApiKeys(ctx context.Context, r api.ListAgentApiKeysRequestObject) (api.ListAgentApiKeysResponseObject, error) {
	keys, err := h.parts.ServiceAccounts.ServiceAccountKeys(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	list, err := h.withClients(ctx, keys, toKeyList(keys))
	if err != nil {
		return nil, err
	}
	return api.ListAgentApiKeys200JSONResponse(list), nil
}

// CreateAgentApiKey implements api.StrictServerInterface.
func (h *Handlers) CreateAgentApiKey(ctx context.Context, r api.CreateAgentApiKeyRequestObject) (api.CreateAgentApiKeyResponseObject, error) {
	issued, err := h.parts.ServiceAccounts.CreateServiceAccountKey(ctx, uuid.UUID(r.AgentId), toNewKey(r.Body))
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.CreateAgentApiKey201JSONResponse(toIssued(issued)), nil
}

// RevokeAgentApiKey implements api.StrictServerInterface.
func (h *Handlers) RevokeAgentApiKey(ctx context.Context, r api.RevokeAgentApiKeyRequestObject) (api.RevokeAgentApiKeyResponseObject, error) {
	if err := h.parts.ServiceAccounts.RevokeServiceAccountKey(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.KeyId)); err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.RevokeAgentApiKey204Response{}, nil
}

// external is err of an operation only an external agent has (ADR
// 0040): a hosted agent the caller manages is ErrWrongRuntime instead of
// not found; anyone else's and any other error stay as they are.
func (h *Handlers) external(ctx context.Context, agentID types.UUID, err error) error {
	return identity.OrWrongRuntime(ctx, h.service, uuid.UUID(agentID), identity.RuntimeExternal, err, identity.ErrNotFound)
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
