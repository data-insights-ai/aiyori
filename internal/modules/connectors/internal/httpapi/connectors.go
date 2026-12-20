// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// ListConnectorServers implements api.StrictServerInterface.
func (h *Handlers) ListConnectorServers(ctx context.Context, _ api.ListConnectorServersRequestObject) (api.ListConnectorServersResponseObject, error) {
	all, err := h.connectors.Servers(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListConnectorServers200JSONResponse{Items: mapped(all, h.toServer)}, nil
}

// CreateConnectorServer implements api.StrictServerInterface.
func (h *Handlers) CreateConnectorServer(ctx context.Context, r api.CreateConnectorServerRequestObject) (api.CreateConnectorServerResponseObject, error) {
	b := r.Body
	in := connectors.NewServer{Name: b.Name, Title: b.Title, URL: b.Url, Auth: connectors.Auth(b.Auth)}
	if b.Description != nil {
		in.Description = *b.Description
	}
	if b.ClientId != nil {
		in.ClientID = *b.ClientId
	}
	if b.Scopes != nil {
		in.Scopes = *b.Scopes
	}
	if b.ChannelsUseOrganization != nil {
		in.ChannelsUseOrganization = *b.ChannelsUseOrganization
	}
	if b.Kind != nil {
		in.Kind = connectors.Kind(*b.Kind)
	}
	s, err := h.connectors.CreateServer(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateConnectorServer201JSONResponse(h.toServer(s)), nil
}

// UpdateConnectorServer implements api.StrictServerInterface.
func (h *Handlers) UpdateConnectorServer(ctx context.Context, r api.UpdateConnectorServerRequestObject) (api.UpdateConnectorServerResponseObject, error) {
	s, err := h.connectors.UpdateServer(ctx, uuid.UUID(r.ServerId), connectors.ServerChange{
		ChannelsUseOrganization: r.Body.ChannelsUseOrganization, Enabled: r.Body.Enabled, OwnApps: r.Body.OwnApps,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateConnectorServer200JSONResponse(h.toServer(s)), nil
}

// DeleteConnectorServer implements api.StrictServerInterface.
func (h *Handlers) DeleteConnectorServer(ctx context.Context, r api.DeleteConnectorServerRequestObject) (api.DeleteConnectorServerResponseObject, error) {
	if err := h.connectors.DeleteServer(ctx, uuid.UUID(r.ServerId)); err != nil {
		return nil, err
	}
	return api.DeleteConnectorServer204Response{}, nil
}

// ListConnectors implements api.StrictServerInterface.
func (h *Handlers) ListConnectors(ctx context.Context, r api.ListConnectorsRequestObject) (api.ListConnectorsResponseObject, error) {
	all, err := h.connectors.List(ctx, connectors.Filter{Scope: connectors.Scope(r.Params.Scope.Stored()), OwnerID: (*uuid.UUID)(r.Params.OwnerId)})
	if err != nil {
		return nil, err
	}
	return api.ListConnectors200JSONResponse{Items: mapped(all, toConnector)}, nil
}

// CreateConnector implements api.StrictServerInterface.
func (h *Handlers) CreateConnector(ctx context.Context, r api.CreateConnectorRequestObject) (api.CreateConnectorResponseObject, error) {
	in := connectors.NewConnector{ServerID: uuid.UUID(r.Body.ServerId), Scope: connectors.Scope(r.Body.Scope.Stored())}
	if r.Body.OwnerId != nil {
		in.OwnerID = uuid.UUID(*r.Body.OwnerId)
	}
	c, err := h.connectors.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateConnector201JSONResponse(toConnector(c)), nil
}

// GetConnector implements api.StrictServerInterface.
func (h *Handlers) GetConnector(ctx context.Context, r api.GetConnectorRequestObject) (api.GetConnectorResponseObject, error) {
	c, err := h.connectors.Connector(ctx, uuid.UUID(r.ConnectorId))
	if err != nil {
		return nil, err
	}
	return api.GetConnector200JSONResponse(toConnector(c)), nil
}

// DeleteConnector implements api.StrictServerInterface.
func (h *Handlers) DeleteConnector(ctx context.Context, r api.DeleteConnectorRequestObject) (api.DeleteConnectorResponseObject, error) {
	if err := h.connectors.Delete(ctx, uuid.UUID(r.ConnectorId)); err != nil {
		return nil, err
	}
	return api.DeleteConnector204Response{}, nil
}

// ImportConnectorSkills implements api.StrictServerInterface.
func (h *Handlers) ImportConnectorSkills(ctx context.Context, r api.ImportConnectorSkillsRequestObject) (api.ImportConnectorSkillsResponseObject, error) {
	c, err := h.connectors.ImportSkills(ctx, uuid.UUID(r.ConnectorId))
	if err != nil {
		return nil, err
	}
	return api.ImportConnectorSkills202JSONResponse(toConnector(c)), nil
}

// ListConnectorConnections implements api.StrictServerInterface.
func (h *Handlers) ListConnectorConnections(
	ctx context.Context, r api.ListConnectorConnectionsRequestObject,
) (api.ListConnectorConnectionsResponseObject, error) {
	all, err := h.connectors.Connections(ctx, connectors.ConnectionFilter{
		Side: connectors.Side(r.Params.Side), OwnerID: (*uuid.UUID)(r.Params.OwnerId),
	})
	if err != nil {
		return nil, err
	}
	return api.ListConnectorConnections200JSONResponse{Items: mapped(all, toConnection)}, nil
}

// StartConnectorSignIn implements api.StrictServerInterface.
func (h *Handlers) StartConnectorSignIn(ctx context.Context, r api.StartConnectorSignInRequestObject) (api.StartConnectorSignInResponseObject, error) {
	in := connectors.SignInStart{
		ServerID: uuid.UUID(r.Body.ServerId), Side: connectors.Side(r.Body.Side), Account: maybe.Value(r.Body.Account), ReturnTo: maybe.Value(r.Body.ReturnTo),
	}
	if r.Body.AppId != nil {
		in.AppID = uuid.UUID(*r.Body.AppId)
	}
	if r.Body.Accesses != nil {
		in.Accesses = *r.Body.Accesses
	}
	if r.Body.OwnerId != nil {
		in.OwnerID = uuid.UUID(*r.Body.OwnerId)
	}
	target, err := h.connectors.StartSignIn(ctx, in)
	if p, ok := connectorRefused(ctx, err); ok {
		return api.StartConnectorSignIn422ApplicationProblemPlusJSONResponse{ConnectorRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.StartConnectorSignIn200JSONResponse{Url: target}, nil
}

// FinishConnectorSignIn implements api.StrictServerInterface.
func (h *Handlers) FinishConnectorSignIn(ctx context.Context, r api.FinishConnectorSignInRequestObject) (api.FinishConnectorSignInResponseObject, error) {
	c, err := h.connectors.FinishSignIn(ctx, connectors.SignInAnswer{
		State: r.Body.State, Code: maybe.Value(r.Body.Code), Iss: maybe.Value(r.Body.Iss), Error: maybe.Value(r.Body.Error),
	})
	if p, ok := connectorRefused(ctx, err); ok {
		return api.FinishConnectorSignIn422ApplicationProblemPlusJSONResponse{ConnectorRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.FinishConnectorSignIn200JSONResponse{Connection: toConnection(c.Connection), ReturnTo: optional(c.ReturnTo)}, nil
}

// ConnectConnectorWithToken implements api.StrictServerInterface.
func (h *Handlers) ConnectConnectorWithToken(
	ctx context.Context, r api.ConnectConnectorWithTokenRequestObject,
) (api.ConnectConnectorWithTokenResponseObject, error) {
	in := connectors.TokenConnection{ServerID: uuid.UUID(r.Body.ServerId), Side: connectors.Side(r.Body.Side), Token: maybe.Value(r.Body.Token)}
	if r.Body.OwnerId != nil {
		in.OwnerID = uuid.UUID(*r.Body.OwnerId)
	}
	c, err := h.connectors.ConnectWithToken(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.ConnectConnectorWithToken200JSONResponse(toConnection(c)), nil
}

// UpdateConnectorConnection implements api.StrictServerInterface.
func (h *Handlers) UpdateConnectorConnection(
	ctx context.Context, r api.UpdateConnectorConnectionRequestObject,
) (api.UpdateConnectorConnectionResponseObject, error) {
	c, err := h.connectors.UpdateConnection(ctx, uuid.UUID(r.ConnectionId), r.Body.Accesses)
	if err != nil {
		return nil, err
	}
	return api.UpdateConnectorConnection200JSONResponse(toConnection(c)), nil
}

// DeleteConnectorConnection implements api.StrictServerInterface.
func (h *Handlers) DeleteConnectorConnection(
	ctx context.Context, r api.DeleteConnectorConnectionRequestObject,
) (api.DeleteConnectorConnectionResponseObject, error) {
	if err := h.connectors.Disconnect(ctx, uuid.UUID(r.ConnectionId)); err != nil {
		return nil, err
	}
	return api.DeleteConnectorConnection204Response{}, nil
}

// GetConnectorClientMetadata implements api.StrictServerInterface.
func (h *Handlers) GetConnectorClientMetadata(
	_ context.Context, _ api.GetConnectorClientMetadataRequestObject,
) (api.GetConnectorClientMetadataResponseObject, error) {
	return api.GetConnectorClientMetadata200JSONResponse(h.connectors.ClientMetadata()), nil
}

// connectorRefused is the problem of a connector step refused for a
// reason the caller can act on.
func connectorRefused(ctx context.Context, err error) (api.ConnectorRefusedApplicationProblemPlusJSONResponse, bool) {
	f, ok := errors.AsType[*connectors.Failed](err)
	if !ok {
		return api.ConnectorRefusedApplicationProblemPlusJSONResponse{}, false
	}
	p := api.ProblemUnprocessable.Problem(ctx, f.Error())
	return api.ConnectorRefusedApplicationProblemPlusJSONResponse{
		Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance, Reason: api.ConnectorProblemReason(f.Problem),
	}, true
}

func ownerOf(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	owner := types.UUID(id)
	return &owner
}

// toServer is an entry of the catalog; a built-in connector's with the
// redirect URI a person's own app registers.
func (h *Handlers) toServer(s connectors.Server) api.ConnectorServer {
	scopes := s.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	builtin := s.Kind == connectors.KindBuiltin
	out := api.ConnectorServer{
		Id: types.UUID(s.ID), Name: s.Name, Title: s.Title, Description: s.Description, Url: s.URL, Kind: api.ConnectorKind(s.Kind), Auth: api.ConnectorAuth(s.Auth),
		ClientId: optional(s.ClientID), Scopes: scopes, Accesses: nonNil(s.Accesses), ChannelsUseOrganization: s.ChannelsUseOrganization,
		Enabled: s.Enabled || !builtin, OwnApps: s.OwnApps && builtin, CreatedBy: types.UUID(s.CreatedBy), CreatedAt: s.CreatedAt,
	}
	if builtin {
		out.RedirectUri = new(h.connectors.RedirectURL())
	}
	return out
}

func toConnector(c connectors.Connector) api.Connector {
	out := api.Connector{
		Id: types.UUID(c.ID), ServerId: types.UUID(c.ServerID), Scope: api.AgentScopeOf(c.Scope), OwnerId: ownerOf(c.OwnerID),
		CreatedBy: types.UUID(c.CreatedBy), CreatedAt: c.CreatedAt, ImportCount: c.Import.Count, ImportedAt: c.Import.At,
	}
	if c.Import.State != "" {
		state := api.ConnectorImportState(c.Import.State)
		out.ImportState = &state
	}
	if c.Import.Problem != "" {
		problem := api.ConnectorProblemReason(c.Import.Problem)
		out.ImportProblem = &problem
	}
	return out
}

func toConnection(c connectors.Connection) api.ConnectorConnection {
	out := api.ConnectorConnection{
		Id: types.UUID(c.ID), ServerId: types.UUID(c.ServerID), Side: api.ConnectionSide(c.Side), OwnerId: ownerOf(c.OwnerID),
		Account: c.Account, App: api.ConnectorApp(c.App), Accesses: nonNil(c.Accesses),
		Issuer: c.Issuer, Scopes: c.Scopes, ExpiresAt: c.ExpiresAt, ConnectedBy: types.UUID(c.ConnectedBy), ConnectedAt: c.ConnectedAt,
		RefreshedAt: c.RefreshedAt,
	}
	if c.Granted != nil {
		out.Granted = &c.Granted
	}
	return out
}

// nonNil is list, or an empty list for none, so the JSON says [].
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// mapped is each of in through to.
func mapped[T, U any](in []T, to func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = to(v)
	}
	return out
}
