// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// connectorsOf is the connectors module's service, which keeps the
// people's Google connections (ADR 0029).
func connectorsOf(core module.Core) (*connectors.Service, error) {
	service, ok := core.Needed[connectors.ModuleName].(*connectors.Service)
	if !ok || service == nil {
		return nil, errors.New("the connectors module offers no service (Module.Needs)")
	}
	return service, nil
}

// googleConnections are the people's Google connections as this module uses
// them (meetings.Connections), on the connectors module's service.
type googleConnections struct{ c *connectors.Service }

// Of implements meetings.Connections: Google's connections alone, the
// one tool whose connections the connectors module keeps.
func (c googleConnections) Of(ctx context.Context, person uuid.UUID, tool meetings.Tool) ([]meetings.Connection, error) {
	if tool != meetings.ToolGoogle {
		return nil, nil
	}
	list, err := c.c.AccountsOf(ctx, google.ModuleName, person)
	out := make([]meetings.Connection, len(list))
	for i, a := range list {
		out[i] = meetings.Connection{ID: a.ID, UserID: a.PersonID, Tool: tool, Account: a.Account, Scopes: a.Scopes, CreatedAt: a.ConnectedAt}
	}
	return out, err
}

// Token implements meetings.Connections.
func (c googleConnections) Token(ctx context.Context, conn meetings.Connection) (string, error) {
	token, err := c.c.AccessToken(ctx, conn.ID)
	if errors.Is(err, connectors.ErrNotConnected) {
		return "", meetings.ErrGrantRefused
	}
	return token, err
}

var _ meetings.Connections = googleConnections{}

// callApps tells whether the connectors module keeps a call provider's
// installation app (meetings.CallApps): Google's, the one built-in
// connector whose accounts create calls.
type callApps struct{ c *connectors.Service }

// HasApp implements meetings.CallApps.
func (a callApps) HasApp(ctx context.Context, tool meetings.Tool) (bool, error) {
	if tool != meetings.ToolGoogle {
		return false, nil
	}
	return a.c.HasInstallationApp(ctx, google.ModuleName)
}

// appChanged hears that a built-in connector's installation app changed
// (connectors.InstallationAppChanged): Google's decides whether /meet is
// offered, and once it went, no call is followed any more.
func appChanged(s *meetings.Service) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		c, err := connectors.AppChangeOf(payload)
		if err != nil || c.Name != google.ModuleName {
			return err
		}
		return s.CallAppChanged(ctx, meetings.ToolGoogle, c.Removed)
	}
}

// googleOf is the google module's service, to which the module adds what
// calls need of a person's Google grant (google.Service.AskAlso), and
// through which Meet's requests go (google.Service.Send).
func googleOf(core module.Core) (*google.Service, error) {
	service, ok := core.Needed[google.ModuleName].(*google.Service)
	if !ok || service == nil {
		return nil, errors.New("the google module offers no service (Module.Needs)")
	}
	return service, nil
}

var _ meetings.CallApps = callApps{}

// googleModule is the google module's name, which the module needs.
const googleModule = google.ModuleName
