// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// An admin finds the administration pages, in English, with their links
// on the website.
func TestTheHandbookThroughTheAPI(t *testing.T) {
	h := newServer(t)
	got := decode[api.HandbookSearchResults](t, do(t, h, http.MethodGet, "/handbook/search?q=billing+policy+AI+keys&limit=5", nil), http.StatusOK)
	if len(got.Items) == 0 {
		t.Fatalf("results %+v", got)
	}
	admin := false
	for _, s := range got.Items {
		if !strings.HasPrefix(s.Link, "/docs/how-to/") || s.Page == "" || s.Text == "" {
			t.Errorf("section %+v", s)
		}
		admin = admin || strings.HasPrefix(s.Link, "/docs/how-to/administer/")
	}
	if !admin {
		t.Errorf("an admin found no administration page: %+v", got.Items)
	}
	if rec := do(t, h, http.MethodGet, "/handbook/search?q=keys&limit=6", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a limit past the bound: %d %s", rec.Code, rec.Body)
	}
}
