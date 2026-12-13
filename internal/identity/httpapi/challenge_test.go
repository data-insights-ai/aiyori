// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

const metadata = "https://chat.example/.well-known/oauth-protected-resource/api/v1/mcp"

// challenges answers as rho-kit's oauth2 server does.
type challenges struct{}

func (challenges) Challenge() string { return `Bearer resource_metadata="` + metadata + `"` }
func (challenges) InvalidToken() string {
	return `Bearer error="invalid_token", resource_metadata="` + metadata + `"`
}
func (challenges) ResourceMetadataURL() string { return metadata }

func answer(status int, challenge string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if challenge != "" {
			w.Header().Set("WWW-Authenticate", challenge)
		}
		w.WriteHeader(status)
	})
}

// An MCP client finds the authorization server from the MCP endpoint's
// 401 and 403 insufficient_scope (RFC 9728), and nowhere else; a 401 for
// a token it presented says invalid_token (RFC 6750 section 3.1).
func TestTheMCPEndpointPointsToItsResourceMetadata(t *testing.T) {
	for _, c := range []struct {
		path, token, challenge string
		status                 int
		want                   string
	}{
		{"/api/v1/mcp", "", "", http.StatusUnauthorized, `Bearer resource_metadata="` + metadata + `"`},
		{"/api/v1/mcp", "Bearer expired", "", http.StatusUnauthorized, `Bearer error="invalid_token", resource_metadata="` + metadata + `"`},
		{"/api/v1/mcp", "Bearer t", `Bearer error="insufficient_scope"`, http.StatusForbidden,
			`Bearer error="insufficient_scope", resource_metadata="` + metadata + `"`},
		{"/api/v1/mcp", "Bearer t", `Bearer error="insufficient_scope", scope="chat:write", resource_metadata="` + metadata + `"`, http.StatusForbidden,
			`Bearer error="insufficient_scope", scope="chat:write", resource_metadata="` + metadata + `"`},
		{"/api/v1/mcp", "", "", http.StatusOK, ""},
		{"/api/v1/elsewhere", "Bearer expired", "", http.StatusUnauthorized, ""},
	} {
		rec := httptest.NewRecorder()
		h := apitest.Validated(t, identityhttp.Challenged(challenges{}, answer(c.status, c.challenge)), "")
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, c.path, nil)
		if c.token != "" {
			req.Header.Set("Authorization", c.token)
		}
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("WWW-Authenticate"); got != c.want {
			t.Errorf("%s %q %d: %q, want %q", c.path, c.token, c.status, got, c.want)
		}
	}
}
