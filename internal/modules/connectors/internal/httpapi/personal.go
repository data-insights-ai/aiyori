// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Personal is the module's part of the personal data (ADR 0016): a
// person's own connectors and connections in their export, by the server
// they name and never with a token, and their own apps never with a
// secret, removed with their account and their
// tokens revoked. Connections they made for a channel or the organization
// stay with that side. It runs after the core's erasure (StageData).
func Personal(s *connectors.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.EraseOf(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			own, err := s.PersonalData(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("connectors", module.All(own.Connectors, func(c connectors.Connector) api.ExportedConnector {
					srv := own.Servers[c.ServerID]
					return api.ExportedConnector{Server: srv.Name, Url: srv.URL, CreatedAt: c.CreatedAt}
				}))
				w.Items("connectorConnections", module.All(own.Connections, func(c connectors.Connection) api.ExportedConnection {
					srv := own.Servers[c.ServerID]
					return api.ExportedConnection{
						Server: srv.Name, Url: srv.URL, Account: c.Account, Subject: c.Subject, Accesses: nonNil(c.Accesses),
						Issuer: c.Issuer, Scopes: c.Scopes, ConnectedAt: c.ConnectedAt,
					}
				}))
				w.Items("connectorApps", module.All(own.Apps, func(a connectors.OwnApp) api.ExportedConnectorApp {
					return api.ExportedConnectorApp{Server: own.Servers[a.ServerID].Name, ClientId: a.ClientID, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
				}))
			}, err
		},
	}
}
