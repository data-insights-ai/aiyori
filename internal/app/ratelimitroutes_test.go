// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	kitbudget "github.com/bds421/rho-kit/data/v2/budget"
	budgetmemory "github.com/bds421/rho-kit/data/v2/budget/memory"
	mwrl "github.com/bds421/rho-kit/httpx/v2/middleware/ratelimit"
	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/unrecorded"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// pathParameter is a parameter of a route's path, {id} or {path...}.
var pathParameter = regexp.MustCompile(`\{[^}]+\}`)

// rho-kit's IP middleware passes a request with a credential uncounted, so
// every route must count it after: one that drops limits.API.Identify or
// Anonymous would let anyone who sends "Authorization: x" past every
// limit. Each route of the contract, each module endpoint, the internal
// port's routes and the WebSocket upgrade counts a made-up credential per
// address: with a budget of one, spent by a request without a credential,
// the second request is refused before the route runs.
func TestEveryRouteCountsAMadeUpCredentialPerAddress(t *testing.T) {
	t.Parallel()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	ip := mwrl.NewLimiter(1, time.Minute, mwrl.WithExempt(limits.Credentialed), mwrl.WithErrorWriter(limits.WriteRefusal))
	app := newTestApp(t, identitytest.NewStore(), "dev")
	handler, internalRoutes := app.routed(t, limits.API{Address: ip, People: mwrl.NewKeyedLimiter(100, time.Minute),
		Keys: mwrl.NewKeyedLimiter(100, time.Minute), Failures: &kitbudget.Fallback{Shared: budgetmemory.New(100, time.Minute, budgetmemory.WithoutSweeper())}})
	public := mwrl.Middleware(ip)(handler)
	internalMux := http.NewServeMux()
	for _, r := range internalRoutes {
		internalMux.Handle(r.pattern, r.handler)
	}
	internal := mwrl.Middleware(ip)(internalMux)

	type route struct {
		pattern string
		handler http.Handler
	}
	routes := []route{{"GET " + realtime.Path, public}}
	for path, item := range spec.Paths.Map() {
		if "/api/v1"+path == unrecorded.Path {
			continue // counted against nobody on purpose; it looks no credential up and refuses one
		}
		for method := range item.Operations() {
			routes = append(routes, route{method + " /api/v1" + path, public})
		}
	}
	for _, e := range api.Endpoints(spec) {
		if e.Access == api.AccessInternal {
			routes = append(routes, route{e.Pattern(), internal})
		} else {
			routes = append(routes, route{e.Pattern(), public})
		}
	}
	if len(internalRoutes) == 0 {
		t.Fatal("no internal route: the test covers none")
	}
	for i, r := range routes {
		method, path, _ := strings.Cut(r.pattern, " ")
		path = pathParameter.ReplaceAllString(path, "0190a0b0-0000-7000-8000-000000000000")
		// Each route from its own address, so one route's count leaves the
		// others' alone.
		address := fmt.Sprintf("10.%d.%d.1:1234", i/256, i%256)
		send := func(handler http.Handler, method, path, authorization string) int {
			req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
			req.RemoteAddr = address
			if authorization != "" {
				req.Header.Set("Authorization", authorization)
			}
			rec := httptest.NewRecorder()
			requestid.WithRequestID(handler).ServeHTTP(rec, req)
			return rec.Code
		}
		if first := send(public, http.MethodGet, "/api/v1/me", ""); first != http.StatusUnauthorized {
			t.Fatalf("%s: the first request answered %d", r.pattern, first)
		}
		if second := send(r.handler, method, path, "x"); second != http.StatusTooManyRequests {
			t.Errorf("%s: a second request with a made-up credential from the address answered %d, want 429", r.pattern, second)
		}
	}
}
