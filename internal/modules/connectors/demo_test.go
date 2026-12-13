// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// On a demo instance no server joins the catalog, not even an admin's.
func TestDemoModeRefusesAConnectorServer(t *testing.T) {
	admin, adminID := session(identity.RoleAdmin)
	service := connectors.NewService(connectors.Ports{
		Store: connectorstest.NewConnectors(), States: oauth2.NewMemoryStateStore(), Admins: admins{adminID}, Now: time.Now, Demo: true,
	})
	in := connectors.NewServer{Name: "drive", Title: "Drive", URL: "https://drive.example/mcp", Auth: connectors.AuthOAuth}
	if _, err := service.CreateServer(admin, in); !errors.Is(err, connectors.ErrForbidden) {
		t.Errorf("a connector server in demo mode = %v, want ErrForbidden", err)
	}
}
