// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A connected tool's access token is bound to the MCP endpoint (docs/explanation/mcp-oauth.md): REST, A2A, AG-UI and the realtime socket refuse it before any
// lookup, so a token a tool holds reaches nothing MCP does not.
func TestAnAccessTokenWorksOnlyAtTheMCPEndpoint(t *testing.T) {
	for _, path := range []string{"/api/v1/identity/me", "/api/v1/a2a", "/api/v1/agui", "/api/v1/realtime/token", "/api/v1/mcp/"} {
		_, err := byKey(context.Background(), nil, "Bearer "+identity.AccessTokenPrefix+"x", "", path)
		if !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("%s: %v, want ErrUnauthenticated", path, err)
		}
	}
}
