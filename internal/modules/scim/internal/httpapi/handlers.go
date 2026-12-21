// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/modules/scim"
)

// Handlers answers the connections' operations of api/modules/scim.yaml.
type Handlers struct {
	provisioning scim.Provisioning
	// endpoint is the SCIM endpoint's public address.
	endpoint string
}

var _ api.ScimOperations = (*Handlers)(nil)

// NewHandlers answers on p; endpoint is the SCIM endpoint's address.
func NewHandlers(p scim.Provisioning, endpoint string) *Handlers {
	return &Handlers{provisioning: p, endpoint: endpoint}
}

func (h *Handlers) toConnection(c provisioning.Connection) api.ScimConnection {
	return api.ScimConnection{
		ProviderId: types.UUID(c.ProviderID), ProviderName: c.ProviderName, AccountId: types.UUID(c.AccountID), Endpoint: h.endpoint,
		CreatedAt: c.CreatedAt, TokenExpiresAt: c.KeyExpiresAt, LastSyncAt: c.LastSyncAt, LastErrorAt: c.LastErrorAt, LastError: optional(c.LastError),
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ListScimConnections implements api.ScimOperations.
func (h *Handlers) ListScimConnections(ctx context.Context, _ api.ListScimConnectionsRequestObject) (api.ListScimConnectionsResponseObject, error) {
	all, err := h.provisioning.Connections(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.ScimConnection, len(all))
	for i, c := range all {
		items[i] = h.toConnection(c)
	}
	return api.ListScimConnections200JSONResponse{Items: items}, nil
}

func (h *Handlers) withToken(c provisioning.Connected) api.ScimConnectionToken {
	return api.ScimConnectionToken{Connection: h.toConnection(c.Connection), Token: c.Token}
}

// CreateScimConnection implements api.ScimOperations.
func (h *Handlers) CreateScimConnection(ctx context.Context, r api.CreateScimConnectionRequestObject) (api.CreateScimConnectionResponseObject, error) {
	c, err := h.provisioning.Connect(ctx, uuid.UUID(r.Body.ProviderId))
	if err != nil {
		return nil, err
	}
	return api.CreateScimConnection201JSONResponse(h.withToken(c)), nil
}

// RotateScimToken implements api.ScimOperations.
func (h *Handlers) RotateScimToken(ctx context.Context, r api.RotateScimTokenRequestObject) (api.RotateScimTokenResponseObject, error) {
	c, err := h.provisioning.RotateToken(ctx, uuid.UUID(r.ProviderId))
	if err != nil {
		return nil, err
	}
	return api.RotateScimToken200JSONResponse(h.withToken(c)), nil
}

// DeleteScimConnection implements api.ScimOperations.
func (h *Handlers) DeleteScimConnection(ctx context.Context, r api.DeleteScimConnectionRequestObject) (api.DeleteScimConnectionResponseObject, error) {
	if err := h.provisioning.Disconnect(ctx, uuid.UUID(r.ProviderId)); err != nil {
		return nil, err
	}
	return api.DeleteScimConnection204Response{}, nil
}

// AdoptScimAccount implements api.ScimOperations.
func (h *Handlers) AdoptScimAccount(ctx context.Context, r api.AdoptScimAccountRequestObject) (api.AdoptScimAccountResponseObject, error) {
	p, err := h.provisioning.Adopt(ctx, uuid.UUID(r.ProviderId), uuid.UUID(r.Body.UserId), r.Body.ExternalId)
	if err != nil {
		return nil, err
	}
	u := p.User
	out := api.User{
		Id: types.UUID(u.ID), Kind: api.Kind(identity.PartyOf(u.Kind)), DisplayName: u.DisplayName,
		Role: api.Role(u.Role), CreatedAt: u.CreatedAt, Disabled: u.Disabled,
		ManagedBy: optional(u.ManagedBy),
	}
	if u.Email != "" {
		out.Email = new(types.Email(u.Email))
	}
	return api.AdoptScimAccount200JSONResponse(out), nil
}
