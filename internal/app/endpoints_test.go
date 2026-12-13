// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// endpointPath is the path of the module endpoint the contract names id
// (x-endpoints), its parameters filled with args in order: the tests reach
// a module's endpoint by its name, as the module list does, not by a path
// the module owns.
func endpointPath(t *testing.T, id string, args ...string) string {
	t.Helper()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range api.Endpoints(spec) {
		if e.Extensions["operationId"] != id {
			continue
		}
		_, path, _ := strings.Cut(e.Pattern(), " ")
		return regexp.MustCompile(`\{[^}]+\}`).ReplaceAllStringFunc(path, func(string) string {
			next := args[0]
			args = args[1:]
			return next
		})
	}
	t.Fatalf("the contract has no endpoint %s", id)
	return ""
}

// identity's routes outside the contract (api/core.yaml x-endpoints) are
// the OAuth protocol endpoints mountOAuth serves under /api/v1, no more
// and no fewer.
func TestTheCoresEndpointsAreTheOAuthProtocol(t *testing.T) {
	t.Parallel()
	h := identitytest.NewStack(t)
	part, err := oauth.New(h.Service, h.Store)
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for pattern := range identityhttp.OAuthEndpoints(part, nil) {
		if _, path, _ := strings.Cut(pattern, " "); strings.HasPrefix(path, api.BasePath+"/") {
			served[pattern] = true
		}
	}
	routes := limits.Routes().Endpoints["identity"]
	for _, e := range routes {
		if !served[e.Pattern()] {
			t.Errorf("the contract lists %s, which mountOAuth does not serve", e.Pattern())
		}
	}
	if len(routes) != len(served) {
		t.Errorf("the contract lists %d routes of identity, mountOAuth serves %d under %s", len(routes), len(served), api.BasePath)
	}
}

// A module's endpoint and its fragment's routes come together: routes
// without an endpoint, an endpoint without routes and routes of a module
// not in the list stop the routes.
func TestEndpointsNeedTheirRoutesAndModule(t *testing.T) {
	t.Parallel()
	routed := moduleRoutes(limits.Routes().Endpoints)
	if len(routed) == 0 {
		t.Fatal("no module lists an endpoint")
	}
	serve := &module.Endpoint{Name: "the test endpoint", Serve: func(module.Calls) (http.Handler, error) { return http.NotFoundHandler(), nil },
		Verify: func(*http.Request) error { return nil }}
	var listed []module.Built
	for name := range routed {
		listed = append(listed, module.Built{Name: name, Endpoint: serve})
	}
	pass := func(h http.Handler) http.Handler { return h }
	if _, err := mountEndpoints(http.NewServeMux(), listed, module.Calls{}, limits.API{}, pass, retries{}, nil); err != nil {
		t.Fatal(err)
	}
	unserved := append([]module.Built{{Name: "plain", Endpoint: serve}}, listed[1:]...)
	unserved = append(unserved, module.Built{Name: listed[0].Name})
	_, err := mountEndpoints(http.NewServeMux(), unserved, module.Calls{}, limits.API{}, pass, retries{}, nil)
	for _, want := range []string{"module plain: it serves an endpoint", "module " + listed[0].Name + ": its fragment lists endpoints"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	_, err = mountEndpoints(http.NewServeMux(), listed[1:], module.Calls{}, limits.API{}, pass, retries{}, nil)
	if err == nil || !strings.Contains(err.Error(), "not listed") {
		t.Errorf("routes of a module not listed: %v", err)
	}
}

// Each access mounts its route as it says: a key route takes an API key
// and refuses a browser session and no one; a signed route takes a
// request without authentication once its Verify accepts it, within its
// body limit, and the handler reads the body Verify read; an internal
// route is not on the public mux and reaches the work role alone.
// verifySigned accepts a request whose X-Signature is "sig:" and its body.
func verifySigned(r *http.Request) error {
	body, err := io.ReadAll(r.Body)
	if err != nil || r.Header.Get("X-Signature") != "sig:"+string(body) {
		return errors.New("not signed")
	}
	return nil
}

func TestEachAccessMountsItsRoute(t *testing.T) {
	t.Parallel()
	reached := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); r.URL.Path == "/api/v1/signed" && string(body) != "event" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	serve := &module.Endpoint{Name: "the test endpoint", Verify: verifySigned, Serve: func(module.Calls) (http.Handler, error) { return reached, nil }}
	signed := func(body, signature string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/signed", strings.NewReader(body))
		if signature != "" {
			r.Header.Set("X-Signature", signature)
		}
		return r
	}
	large := strings.Repeat("x", limits.MaxBody+1)
	routes := map[string][]api.Endpoint{"m": {
		{Module: "m", Method: http.MethodPost, Path: "/keyed", Access: api.AccessKey},
		{Module: "m", Method: http.MethodPost, Path: "/signed", Access: api.AccessSigned},
		{Module: "m", Method: http.MethodPost, Path: "/internal/m", Access: api.AccessInternal},
	}}
	mux := http.NewServeMux()
	internal, err := mountModule(mux, serve, routes)
	if err != nil || len(internal) != 1 || internal[0].pattern != "POST /internal/m" {
		t.Fatalf("internal %+v, %v", internal, err)
	}
	work, _ := url.Parse(workPeer)
	web, _ := url.Parse("spiffe://aiyori/web")
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7()})
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	webOnly, webAndWork := withInternal([]*url.URL{web}, mux, internal), withInternal([]*url.URL{web, work}, mux, internal)
	for _, c := range []struct {
		name string
		h    http.Handler
		r    *http.Request
		want int
	}{
		{"key route with a key", mux, httptest.NewRequestWithContext(key, http.MethodPost, "/api/v1/keyed", nil), http.StatusAccepted},
		{"key route with a session", mux, httptest.NewRequestWithContext(session, http.MethodPost, "/api/v1/keyed", nil), http.StatusForbidden},
		{"key route with no one", mux, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/keyed", nil), http.StatusUnauthorized},
		{"signed route, signed", mux, signed("event", "sig:event"), http.StatusAccepted},
		{"signed route, unsigned", mux, signed("event", ""), http.StatusUnauthorized},
		{"signed route, signed wrongly", mux, signed("event", "sig:other"), http.StatusUnauthorized},
		{"signed route, over its limit", mux, signed(large, "sig:"+large), http.StatusRequestEntityTooLarge},
		{"internal route on the public mux", mux, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/internal/m", nil), http.StatusNotFound},
		{"internal route to the work role", webOnly, peerRequest(t, http.MethodPost, workPeer, "/internal/m"), http.StatusAccepted},
		{"internal route to web", webAndWork, peerRequest(t, http.MethodPost, web.String(), "/internal/m"), http.StatusForbidden},
	} {
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, c.r)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}

// A signed route whose endpoint has no Verify stops the routes: no
// request of it would be checked.
func TestASignedRouteNeedsVerify(t *testing.T) {
	t.Parallel()
	serve := &module.Endpoint{Name: "the test endpoint", Serve: func(module.Calls) (http.Handler, error) { return http.NotFoundHandler(), nil }}
	routes := map[string][]api.Endpoint{"m": {{Module: "m", Method: http.MethodPost, Path: "/signed", Access: api.AccessSigned}}}
	_, err := mountModule(http.NewServeMux(), serve, routes)
	if err == nil || !strings.Contains(err.Error(), "no Verify") {
		t.Errorf("a signed route without Verify: %v", err)
	}
}

// passSigned checks the test's signed route against nothing.
var passSigned = signedRequests{"POST /api/v1/signed": func(next http.Handler) http.HandlerFunc { return next.ServeHTTP }}

// mountModule mounts the routes of one module m, served by serve, on mux.
func mountModule(mux *http.ServeMux, serve *module.Endpoint, routes map[string][]api.Endpoint) ([]internalRoute, error) {
	same := func(h http.Handler) http.Handler { return h }
	return mountRoutes(mux, []module.Built{{Name: "m", Endpoint: serve}}, routes, passSigned, module.Calls{}, limits.API{}, same, retries{}, nil)
}

// A switched-off module refuses its keyed and signed routes, while the
// work role's internal calls still reach it, so runs under way finish.
func TestASwitchedOffModuleKeepsItsInternalRoutes(t *testing.T) {
	t.Parallel()
	reached := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	serve := &module.Endpoint{Name: "the test endpoint", Verify: func(*http.Request) error { return nil },
		Serve: func(module.Calls) (http.Handler, error) { return reached, nil }}
	routes := map[string][]api.Endpoint{"m": {
		{Module: "m", Method: http.MethodPost, Path: "/keyed", Access: api.AccessKey},
		{Module: "m", Method: http.MethodPost, Path: "/signed", Access: api.AccessSigned},
		{Module: "m", Method: http.MethodPost, Path: "/internal/m", Access: api.AccessInternal},
	}}
	off := newTestSwitches()
	off.set("m", false)
	problem := func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusServiceUnavailable) }
	mux := http.NewServeMux()
	same := func(h http.Handler) http.Handler { return h }
	internal, err := mountRoutes(mux, []module.Built{{Name: "m", Endpoint: serve}}, routes, passSigned, module.Calls{}, limits.API{}, same, retries{},
		switchedEndpoints(off, problem))
	if err != nil {
		t.Fatal(err)
	}
	work, _ := url.Parse(workPeer)
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7()})
	for _, c := range []struct {
		name string
		h    http.Handler
		r    *http.Request
		want int
	}{
		{"key route", mux, httptest.NewRequestWithContext(key, http.MethodPost, "/api/v1/keyed", nil), http.StatusServiceUnavailable},
		{"signed route", mux, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/signed", nil), http.StatusServiceUnavailable},
		{"internal route", withInternal([]*url.URL{work}, mux, internal), peerRequest(t, http.MethodPost, workPeer, "/internal/m"), http.StatusAccepted},
	} {
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, c.r)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}
