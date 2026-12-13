// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// operationPath is the route of the operation (its Go name) from the
// contract, as a module's route is named only there.
func operationPath(t *testing.T, operationID string) string {
	t.Helper()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range spec.Paths.Map() {
		for _, op := range item.Operations() {
			if op.OperationID == operationID {
				return "/api/v1" + path
			}
		}
	}
	t.Fatalf("no operation %s", operationID)
	return ""
}

func call(t *testing.T, handler http.Handler, method, path, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// Outside demo mode the visit route answers 404 and the sign-in options
// do not mention the demo.
func TestTheDemoRouteIsGoneOutsideDemoMode(t *testing.T) {
	t.Parallel()
	handler := testRoutes(t, "dev")
	if rec := call(t, handler, http.MethodPost, operationPath(t, "StartDemoVisit"), "https://chat.example"); rec.Code != http.StatusNotFound {
		t.Errorf("a visit outside demo mode: %d %s", rec.Code, rec.Body)
	}
	rec := call(t, handler, http.MethodGet, "/api/v1/sign-on", "")
	var options map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &options); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("sign-on options: %d %s", rec.Code, rec.Body)
	}
	if _, ok := options["demo"]; ok {
		t.Errorf("the sign-on options outside demo mode mention the demo: %v", options)
	}
}

// In demo mode a visit needs the web app's Origin, as every browser
// change does, and then signs the visitor in with the session cookie.
func TestADemoVisitStartsFromTheWebApp(t *testing.T) {
	t.Parallel()
	demo := identity.WithDemo(identity.DemoSettings{Language: "en", MaxVisitors: 5})
	handler := newTestAppWith(t, identitytest.NewStore(), "dev", []identity.Option{demo}).handler
	if rec := call(t, handler, http.MethodPost, operationPath(t, "StartDemoVisit"), ""); rec.Code != http.StatusForbidden {
		t.Errorf("a visit without Origin: %d %s", rec.Code, rec.Body)
	}
	rec := call(t, handler, http.MethodPost, operationPath(t, "StartDemoVisit"), "https://chat.example")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Set-Cookie"), identityhttp.CookieName+"=") {
		t.Errorf("a visit: %d, Set-Cookie %q, %s", rec.Code, rec.Header().Get("Set-Cookie"), rec.Body)
	}
	options := call(t, handler, http.MethodGet, "/api/v1/sign-on", "")
	if !strings.Contains(options.Body.String(), `"demo":true`) {
		t.Errorf("the sign-on options in demo mode: %s", options.Body)
	}
}
