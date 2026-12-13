// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// A cookie of a session that has ended is removed with sign-out's
// attributes, so the browser sends it at most once more; a request without
// one is left alone.
func TestACookieOfAnEndedSessionIsRemoved(t *testing.T) {
	t.Parallel()
	c, _ := newClient(t)
	c.cookie = &http.Cookie{Name: httpapi.CookieName, Value: "ended"}
	rec := c.do(http.MethodGet, "/me", nil)
	set := rec.Header().Get("Set-Cookie")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("an ended session: %d", rec.Code)
	}
	for _, want := range []string{httpapi.CookieName + "=", "Path=/", "Max-Age=0", "HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(set, want) {
			t.Errorf("Set-Cookie %q lacks %s", set, want)
		}
	}
	c.cookie = nil
	if rec := c.do(http.MethodGet, "/me", nil); rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("no cookie, yet %q", rec.Header().Get("Set-Cookie"))
	}
}
