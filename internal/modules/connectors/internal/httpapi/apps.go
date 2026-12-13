// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// ListConnectorApps implements api.StrictServerInterface.
func (h *Handlers) ListConnectorApps(ctx context.Context, _ api.ListConnectorAppsRequestObject) (api.ListConnectorAppsResponseObject, error) {
	apps, err := h.connectors.OwnApps(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListConnectorApps200JSONResponse{Items: mapped(apps, toApp)}, nil
}

// CreateConnectorApp implements api.StrictServerInterface.
func (h *Handlers) CreateConnectorApp(ctx context.Context, r api.CreateConnectorAppRequestObject) (api.CreateConnectorAppResponseObject, error) {
	a, err := h.connectors.AddOwnApp(ctx, connectors.NewOwnApp{
		ServerID: uuid.UUID(r.Body.ServerId), ClientID: r.Body.ClientId, ClientSecret: maybe.Value(r.Body.ClientSecret),
	})
	if p, ok := connectorRefused(ctx, err); ok {
		return api.CreateConnectorApp422ApplicationProblemPlusJSONResponse{ConnectorRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateConnectorApp201JSONResponse(toApp(a)), nil
}

// UpdateConnectorApp implements api.StrictServerInterface.
func (h *Handlers) UpdateConnectorApp(ctx context.Context, r api.UpdateConnectorAppRequestObject) (api.UpdateConnectorAppResponseObject, error) {
	a, err := h.connectors.ReplaceOwnAppSecret(ctx, uuid.UUID(r.AppId), maybe.Value(r.Body.ClientSecret))
	if err != nil {
		return nil, err
	}
	return api.UpdateConnectorApp200JSONResponse(toApp(a)), nil
}

// DeleteConnectorApp implements api.StrictServerInterface.
func (h *Handlers) DeleteConnectorApp(ctx context.Context, r api.DeleteConnectorAppRequestObject) (api.DeleteConnectorAppResponseObject, error) {
	if err := h.connectors.RemoveOwnApp(ctx, uuid.UUID(r.AppId)); err != nil {
		return nil, err
	}
	return api.DeleteConnectorApp204Response{}, nil
}

func toApp(a connectors.OwnApp) api.ConnectorOwnApp {
	return api.ConnectorOwnApp{
		Id: types.UUID(a.ID), ServerId: types.UUID(a.ServerID), ClientId: a.ClientID, Accounts: nonNil(a.Accounts), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// GetConnectorInstallationApp implements api.StrictServerInterface.
func (h *Handlers) GetConnectorInstallationApp(
	ctx context.Context, r api.GetConnectorInstallationAppRequestObject,
) (api.GetConnectorInstallationAppResponseObject, error) {
	a, err := h.connectors.InstallationApp(ctx, uuid.UUID(r.ServerId))
	if err != nil {
		return nil, err
	}
	return api.GetConnectorInstallationApp200JSONResponse(toInstallationApp(a)), nil
}

// SetConnectorInstallationApp implements api.StrictServerInterface.
func (h *Handlers) SetConnectorInstallationApp(
	ctx context.Context, r api.SetConnectorInstallationAppRequestObject,
) (api.SetConnectorInstallationAppResponseObject, error) {
	a, err := h.connectors.SetInstallationApp(ctx, uuid.UUID(r.ServerId), connectors.NewInstallationApp{
		ClientID: r.Body.ClientId, ClientSecret: maybe.Value(r.Body.ClientSecret),
	})
	if err != nil {
		return nil, err
	}
	return api.SetConnectorInstallationApp200JSONResponse(toInstallationApp(a)), nil
}

// DeleteConnectorInstallationApp implements api.StrictServerInterface.
func (h *Handlers) DeleteConnectorInstallationApp(
	ctx context.Context, r api.DeleteConnectorInstallationAppRequestObject,
) (api.DeleteConnectorInstallationAppResponseObject, error) {
	if err := h.connectors.RemoveInstallationApp(ctx, uuid.UUID(r.ServerId)); err != nil {
		return nil, err
	}
	return api.DeleteConnectorInstallationApp204Response{}, nil
}

func toInstallationApp(a connectors.InstallationApp) api.ConnectorInstallationApp {
	return api.ConnectorInstallationApp{ServerId: types.UUID(a.ServerID), ClientId: a.ClientID, UpdatedBy: types.UUID(a.UpdatedBy), UpdatedAt: a.UpdatedAt}
}
