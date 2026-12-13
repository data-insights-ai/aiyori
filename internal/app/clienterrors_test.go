// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"

	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// Only the web app in a signed-in browser session reports its failures,
// from the app's own origin and within the contract's bounds; an API key,
// a request without a session and one from another site are refused.
func TestOnlyASignedInBrowserReportsFailures(t *testing.T) {
	t.Parallel()
	w := limitedWorld{keyWorld: newKeyWorld(t)}
	session := w.browser(t, w.owner)
	report := `{"kind":"boundary","name":"TypeError","message":"x is undefined","page":"/channels","release":"0.1.35"}`
	tooLong := `{"kind":"error","message":"` + strings.Repeat("a", 1001) + `"}`
	for _, c := range []struct {
		name, cookie, origin, key, body string
		want                            int
	}{
		{"the web app", session, "https://chat.example", "", report, http.StatusNoContent},
		{"too long", session, "https://chat.example", "", tooLong, http.StatusBadRequest},
		{"unknown kind", session, "https://chat.example", "", `{"kind":"crash"}`, http.StatusBadRequest},
		{"another site", session, "https://evil.example", "", report, http.StatusForbidden},
		{"no session", "", "https://chat.example", "", report, http.StatusUnauthorized},
		{"an API key", "", "", w.token, report, http.StatusForbidden},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/client-errors", strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		if c.cookie != "" {
			req.AddCookie(&http.Cookie{Name: identityhttp.CookieName, Value: c.cookie})
		}
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.key != "" {
			req.Header.Set("Authorization", "Bearer "+c.key)
		}
		rec := httptest.NewRecorder()
		requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, rec.Code, rec.Body, c.want)
		}
	}
}
