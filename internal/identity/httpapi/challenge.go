// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Challenges are the protected resource's Bearer challenges (rho-kit's
// oauth2 server.Server), each naming its resource metadata.
type Challenges interface {
	// Challenge is a 401's for a call that presented no token.
	Challenge() string
	// InvalidToken is a 401's for a token that is unknown, expired or
	// revoked (RFC 6750 section 3.1).
	InvalidToken() string
	// ResourceMetadataURL is where the resource's metadata is.
	ResourceMetadataURL() string
}

// Challenged points an MCP client from the MCP endpoint's 401, and from
// its 403 insufficient_scope, to the endpoint's protected resource
// metadata (RFC 9728 section 5.1), where it finds the authorization
// server to sign in with (docs/explanation/mcp-oauth.md); a 401 for a token that was presented
// says error="invalid_token", so the client refreshes or signs in again
// rather than retrying it. The 401 comes from the key middleware before
// the module runs, so the app wraps its whole handler in it.
func Challenged(challenges Challenges, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != identity.MCPPath {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&challenge{ResponseWriter: w, challenges: challenges, presented: r.Header.Get("Authorization") != ""}, r)
	})
}

// challenge adds resource_metadata to the answer's Bearer challenge.
type challenge struct {
	http.ResponseWriter
	challenges Challenges
	presented  bool
}

func (c *challenge) WriteHeader(status int) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		switch h := c.Header().Get("WWW-Authenticate"); {
		case strings.Contains(h, "resource_metadata="): // the authorization server named it (InsufficientScope)
		case strings.HasPrefix(h, "Bearer "):
			c.Header().Set("WWW-Authenticate", h+", resource_metadata="+strconv.Quote(c.challenges.ResourceMetadataURL()))
		case h == "" && status == http.StatusUnauthorized && c.presented:
			c.Header().Set("WWW-Authenticate", c.challenges.InvalidToken())
		case h == "" && status == http.StatusUnauthorized:
			c.Header().Set("WWW-Authenticate", c.challenges.Challenge())
		}
	}
	c.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the connection (flushes).
func (c *challenge) Unwrap() http.ResponseWriter { return c.ResponseWriter }
