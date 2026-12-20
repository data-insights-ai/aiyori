// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// StartOAuthRequest implements api.StrictServerInterface.
func (h *Handlers) StartOAuthRequest(ctx context.Context, r api.StartOAuthRequestRequestObject) (api.StartOAuthRequestResponseObject, error) {
	started, err := h.parts.OAuth.Start(ctx, r.Body.Query)
	if err != nil {
		return nil, err
	}
	var out api.OAuthStarted
	switch {
	case started.Consent != nil:
		out.Request = new(toConsent(*started.Consent))
	case started.RedirectTo != "":
		out.RedirectTo = &started.RedirectTo
	default:
		out.Refused = new(api.OAuthStartedRefused(started.Refused))
	}
	return api.StartOAuthRequest200JSONResponse(out), nil
}

// GetOAuthRequest implements api.StrictServerInterface.
func (h *Handlers) GetOAuthRequest(ctx context.Context, r api.GetOAuthRequestRequestObject) (api.GetOAuthRequestResponseObject, error) {
	c, err := h.parts.OAuth.Request(ctx, uuid.UUID(r.RequestId))
	if err != nil {
		return nil, err
	}
	return api.GetOAuthRequest200JSONResponse(toConsent(c)), nil
}

func toConsent(c oauth.Consent) api.OAuthRequest {
	out := api.OAuthRequest{
		Id: types.UUID(c.ID), Client: toClientSummary(c.Client, nil), RedirectUri: c.RedirectURI, Scopes: nonNil(c.Scopes),
		MayConsent: c.MayConsent, OwnerReading: c.OwnerReading, ExpiresAt: c.ExpiresAt,
	}
	if len(c.Refused) > 0 {
		out.Refused = &c.Refused
	}
	if len(c.Granted) > 0 {
		granted := make([]api.OAuthGrantSummary, len(c.Granted))
		for i, k := range c.Granted {
			granted[i] = api.OAuthGrantSummary{
				KeyId: types.UUID(k.ID), ServiceAccountId: types.UUID(k.UserID), Scopes: k.Scopes, ExpiresAt: k.ExpiresAt,
				MessageIsYes: k.OwnerMessageYes,
			}
		}
		out.Granted = &granted
	}
	return out
}

// ApproveOAuthRequest implements api.StrictServerInterface.
func (h *Handlers) ApproveOAuthRequest(ctx context.Context, r api.ApproveOAuthRequestRequestObject) (api.ApproveOAuthRequestResponseObject, error) {
	b := r.Body
	a := oauth.Approval{
		NewServiceAccount: maybe.Value(b.NewServiceAccount), Scopes: b.Scopes, Channels: optionalUUIDs(b.Channels), ExpiresAt: b.ExpiresAt,
		MessageIsYes: b.MessageIsYes,
	}
	if b.ServiceAccountId != nil {
		a.ServiceAccountID = new(uuid.UUID(*b.ServiceAccountId))
	}
	to, err := h.parts.OAuth.Approve(ctx, uuid.UUID(r.RequestId), a)
	if err != nil {
		return nil, err
	}
	return api.ApproveOAuthRequest200JSONResponse{RedirectTo: to}, nil
}

// RefuseOAuthRequest implements api.StrictServerInterface.
func (h *Handlers) RefuseOAuthRequest(ctx context.Context, r api.RefuseOAuthRequestRequestObject) (api.RefuseOAuthRequestResponseObject, error) {
	to, err := h.parts.OAuth.Refuse(ctx, uuid.UUID(r.RequestId))
	if err != nil {
		return nil, err
	}
	return api.RefuseOAuthRequest200JSONResponse{RedirectTo: to}, nil
}

// ListOAuthClients implements api.StrictServerInterface.
func (h *Handlers) ListOAuthClients(ctx context.Context, _ api.ListOAuthClientsRequestObject) (api.ListOAuthClientsResponseObject, error) {
	clients, err := h.parts.OAuth.Clients(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.OAuthClient, len(clients))
	for i, c := range clients {
		items[i] = toOAuthClient(c)
	}
	return api.ListOAuthClients200JSONResponse{Items: items}, nil
}

// CreateOAuthClient implements api.StrictServerInterface.
func (h *Handlers) CreateOAuthClient(ctx context.Context, r api.CreateOAuthClientRequestObject) (api.CreateOAuthClientResponseObject, error) {
	b := r.Body
	reg, err := h.parts.OAuth.RegisterClient(ctx, oauth.NewClient{Name: b.Name, RedirectURIs: b.RedirectUris, Confidential: maybe.Value(b.Confidential)})
	if err != nil {
		return nil, err
	}
	out := api.OAuthClientCreated{Client: toOAuthClient(reg.Client)}
	if reg.Secret != "" {
		out.ClientSecret = &reg.Secret
	}
	return api.CreateOAuthClient201JSONResponse(out), nil
}

// UpdateOAuthClient implements api.StrictServerInterface.
func (h *Handlers) UpdateOAuthClient(ctx context.Context, r api.UpdateOAuthClientRequestObject) (api.UpdateOAuthClientResponseObject, error) {
	ch := oauth.ClientChange{Name: r.Body.Name}
	if r.Body.RedirectUris != nil {
		ch.RedirectURIs = *r.Body.RedirectUris
	}
	c, err := h.parts.OAuth.ChangeClient(ctx, r.ClientId, ch)
	if err != nil {
		return nil, err
	}
	return api.UpdateOAuthClient200JSONResponse(toOAuthClient(c)), nil
}

// DeleteOAuthClient implements api.StrictServerInterface.
func (h *Handlers) DeleteOAuthClient(ctx context.Context, r api.DeleteOAuthClientRequestObject) (api.DeleteOAuthClientResponseObject, error) {
	if err := h.parts.OAuth.DeleteClient(ctx, r.ClientId); err != nil {
		return nil, err
	}
	return api.DeleteOAuthClient204Response{}, nil
}

func toOAuthClient(c identity.OAuthClient) api.OAuthClient {
	return api.OAuthClient{Id: c.ID, Name: c.Name, RedirectUris: c.RedirectURIs, Confidential: c.SecretHash != nil, CreatedAt: c.CreatedAt}
}

// ListOwnerAccessRequests implements api.StrictServerInterface.
func (h *Handlers) ListOwnerAccessRequests(ctx context.Context, _ api.ListOwnerAccessRequestsRequestObject) (api.ListOwnerAccessRequestsResponseObject, error) {
	waiting, err := h.parts.OAuth.WaitingForMe(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.OwnerAccessRequest, len(waiting))
	for i, v := range waiting {
		items[i] = toOwnerAccess(v)
	}
	return api.ListOwnerAccessRequests200JSONResponse{Items: items}, nil
}

// RequestOwnerAccess implements api.StrictServerInterface.
func (h *Handlers) RequestOwnerAccess(ctx context.Context, r api.RequestOwnerAccessRequestObject) (api.RequestOwnerAccessResponseObject, error) {
	b := r.Body
	v, err := h.parts.OAuth.RequestOwnerAccess(ctx, oauth.OwnerAccessRequest{
		Scopes: b.Scopes, Channels: optionalUUIDs(b.Channels), Reason: b.Reason, MessageID: (*uuid.UUID)(b.MessageId),
	})
	if err != nil {
		return nil, err
	}
	return api.RequestOwnerAccess201JSONResponse(toOwnerAccess(v)), nil
}

// GetOwnerAccessRequest implements api.StrictServerInterface.
func (h *Handlers) GetOwnerAccessRequest(ctx context.Context, r api.GetOwnerAccessRequestRequestObject) (api.GetOwnerAccessRequestResponseObject, error) {
	v, err := h.parts.OAuth.OwnerAccessByID(ctx, uuid.UUID(r.RequestId))
	if err != nil {
		return nil, err
	}
	return api.GetOwnerAccessRequest200JSONResponse(toOwnerAccess(v)), nil
}

// DecideOwnerAccess implements api.StrictServerInterface.
func (h *Handlers) DecideOwnerAccess(ctx context.Context, r api.DecideOwnerAccessRequestObject) (api.DecideOwnerAccessResponseObject, error) {
	v, err := h.parts.OAuth.Decide(ctx, uuid.UUID(r.RequestId), string(r.Body.Decision))
	if err != nil {
		return nil, err
	}
	return api.DecideOwnerAccess200JSONResponse(toOwnerAccess(v)), nil
}

// EndAgentOwnerAccess implements api.StrictServerInterface.
func (h *Handlers) EndAgentOwnerAccess(ctx context.Context, r api.EndAgentOwnerAccessRequestObject) (api.EndAgentOwnerAccessResponseObject, error) {
	if err := h.parts.OAuth.EndOwnerAccess(ctx, uuid.UUID(r.AgentId), uuid.UUID(r.KeyId)); err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.EndAgentOwnerAccess204Response{}, nil
}

func toOwnerAccess(v oauth.OwnerAccessView) api.OwnerAccessRequest {
	out := api.OwnerAccessRequest{
		Id: types.UUID(v.ID), KeyId: types.UUID(v.KeyID), ServiceAccountId: types.UUID(v.ServiceAccountID), Client: toClientSummary(v.Client, nil),
		Scopes: v.Scopes, Reason: v.Reason, State: api.OwnerAccessRequestState(v.State), CreatedAt: v.CreatedAt, Until: v.Until,
		ChannelId: (*types.UUID)(v.ChannelID), MessageId: (*types.UUID)(v.MessageID),
	}
	if v.Channels != nil {
		channels := make([]types.UUID, len(v.Channels))
		for i, id := range v.Channels {
			channels[i] = types.UUID(id)
		}
		out.Channels = &channels
	}
	return out
}

func toClientSummary(c oauth.ClientSummary, ownerAccessUntil *time.Time) api.OAuthClientSummary {
	return api.OAuthClientSummary{
		Id: c.ID, Name: c.Name, ProvenHost: c.ProvenHost, Confirmed: c.Confirmed, Source: api.OAuthClientSummarySource(c.Source),
		OwnerAccessUntil: ownerAccessUntil,
	}
}

// optionalUUIDs keeps a list left out as nil: all channels.
func optionalUUIDs(ids *[]types.UUID) []uuid.UUID {
	if ids == nil {
		return nil
	}
	return uuids(*ids)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// withClients names each grant's client in a key listing.
func (h *Handlers) withClients(ctx context.Context, keys []identity.APIKey, list api.ApiKeyList) (api.ApiKeyList, error) {
	clients, err := h.parts.OAuth.ClientsOf(ctx, keys)
	if err != nil {
		return api.ApiKeyList{}, err
	}
	for i, k := range keys {
		if c, ok := clients[k.ID]; ok {
			list.Items[i].Client = new(toClientSummary(c.ClientSummary, c.OwnerAccessUntil))
		}
	}
	return list, nil
}

// OAuthEndpoints are the protocol's endpoints (core.yaml x-endpoints,
// x-access open) and its discovery documents at the site's root, by
// pattern: the kit's handlers, answering 404 while the workspace's
// mcpOAuth is off, with Dynamic Client Registration within its limits.
func OAuthEndpoints(part *oauth.Service, problem func(http.ResponseWriter, *http.Request, error)) map[string]http.Handler {
	srv := part.Server()
	open := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := part.Open(r.Context()); err != nil {
				problem(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	register := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := part.Registering(r.Context()); err != nil {
			problem(w, r, err)
			return
		}
		srv.RegistrationHandler().ServeHTTP(w, r)
	})
	resource := open(srv.ResourceMetadataHandler())
	return map[string]http.Handler{
		"POST " + oauth.TokenPath:                              open(srv.TokenHandler()),
		"POST " + oauth.RevocationPath:                         open(srv.RevocationHandler()),
		"POST " + oauth.RegistrationPath:                       open(register),
		"GET " + oauth.ServerMetadataPath:                      open(srv.ServerMetadataHandler()),
		"GET " + oauth.ResourceMetadataPath:                    resource,
		"GET " + oauth.ResourceMetadataPath + identity.MCPPath: resource,
	}
}
