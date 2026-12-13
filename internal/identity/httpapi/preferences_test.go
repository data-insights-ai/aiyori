// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// An agent reads the preferences with a read key and changes them with a
// write key, as the web app does with its session.
func TestPreferencesOverHTTPWithASessionAndKeys(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)

	rec := c.do(http.MethodPatch, "/me/preferences", map[string]string{"theme": "dark", "timeFormat": "h24"})
	got := decode[api.Preferences](t, rec)
	if rec.Code != http.StatusOK || got.Theme != api.ThemeDark || got.TimeFormat != api.TimeFormatH24 || got.Density != api.DensityComfortable {
		t.Fatalf("PATCH: %d %+v", rec.Code, got)
	}
	if rec := c.do(http.MethodPatch, "/me/preferences", map[string]string{"theme": "blue"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown theme: %d %s", rec.Code, rec.Body)
	}

	reader := c.withKey(identity.ScopeIdentityRead)
	if got := decode[api.Preferences](t, reader.do(http.MethodGet, "/me/preferences", nil)); got.Theme != api.ThemeDark {
		t.Errorf("GET with a read key: %+v", got)
	}
	if rec := reader.do(http.MethodPatch, "/me/preferences", map[string]string{"theme": "light"}); rec.Code != http.StatusForbidden {
		t.Errorf("PATCH with a read key: %d", rec.Code)
	}
	writer := c.withKey(identity.ScopeIdentityWrite)
	if rec := writer.do(http.MethodPatch, "/me/preferences", map[string]string{"language": "es"}); rec.Code != http.StatusOK {
		t.Errorf("PATCH with a write key: %d %s", rec.Code, rec.Body)
	}
}
