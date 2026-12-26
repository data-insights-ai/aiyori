// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// mountEndpoints serves each module's Endpoint on the routes its fragment
// lists (x-endpoints), each as its access says: a key route behind
// authenticated and for API keys alone, a signed one with its body limit
// and no authentication, its endpoint's Verify first, an internal
// one returned for the internal port. An endpoint calls the contract's
// operations unwrapped by the outer mux's route capture, so a call is
// labeled as the endpoint's route, not as the first operation it ran.
// Every request counts once against its key (authenticated), and one
// that counts per call each operation again (calls.Limits); a signed or
// internal request with a credential header counts per address
// (limits.API.Anonymous). A
// module that serves an endpoint without routes, or routes without an
// endpoint, and routes of a module not listed fail.
func mountEndpoints(
	mux *http.ServeMux, built []module.Built, calls module.Calls,
	requests limits.API, authenticated func(http.Handler) http.Handler, keep retries, gate endpointGate,
) ([]internalRoute, error) {
	checks, err := signedChecks()
	if err != nil {
		return nil, err
	}
	return mountRoutes(mux, built, moduleRoutes(limits.Routes().Endpoints), checks, calls, requests, authenticated, keep, gate)
}

// mountRoutes mounts the endpoints of built on routes, by module.
func mountRoutes(mux *http.ServeMux, built []module.Built, routes map[string][]api.Endpoint, checks signedRequests, calls module.Calls, requests limits.API,
	authenticated func(http.Handler) http.Handler, keep retries, gate endpointGate,
) ([]internalRoute, error) {
	listed := map[string]bool{}
	var internal []internalRoute
	var errs []error
	for _, b := range built {
		listed[b.Name] = true
		h, err := endpointOf(b, routes[b.Name], calls)
		if err != nil || h == nil {
			errs = append(errs, err)
			continue
		}
		// A switched-off module refuses outside callers; the work role's
		// internal calls go on, so runs under way finish.
		gated := gate.of(b.Name, h)
		keyed := requireKey(b.Endpoint.Name, gated)
		for _, e := range routes[b.Name] {
			switch e.Access {
			case api.AccessKey:
				mux.Handle(e.Pattern(), authenticated(keyed))
			case api.AccessSigned:
				signed, err := checks.signed(e.Pattern(), b.Endpoint.Verify, keep.of(e.Pattern(), gated), calls.Problem)
				if err != nil {
					errs = append(errs, fmt.Errorf("module %s: %w", b.Name, err))
					continue
				}
				mux.Handle(e.Pattern(), requests.Anonymous(signed))
			case api.AccessInternal:
				internal = append(internal, internalRoute{pattern: e.Pattern(), handler: requests.Anonymous(h)})
			}
		}
	}
	for name := range routes {
		if !listed[name] {
			errs = append(errs, fmt.Errorf("api/modules/%s.yaml lists endpoints of a module that is not listed", name))
		}
	}
	return internal, errors.Join(errs...)
}

// endpointGate refuses a request to a module's endpoint while the module
// is off (switches.Endpoint); nil refuses none.
type endpointGate func(module string) func(http.Handler) http.Handler

func (g endpointGate) of(module string, h http.Handler) http.Handler {
	if g == nil {
		return h
	}
	return g(module)(h)
}

// endpointOf is b's endpoint, built; nil for none.
func endpointOf(b module.Built, routes []api.Endpoint, calls module.Calls) (http.Handler, error) {
	e := b.Endpoint
	switch {
	case e == nil && len(routes) == 0:
		return nil, nil
	case e == nil:
		return nil, fmt.Errorf("module %s: its fragment lists endpoints it does not serve", b.Name)
	case len(routes) == 0:
		return nil, fmt.Errorf("module %s: it serves an endpoint its fragment lists no route for (x-endpoints)", b.Name)
	}
	if !e.PerCall {
		calls.Limits = nil
	}
	h, err := e.Serve(calls)
	if err != nil {
		return nil, fmt.Errorf("module %s: %w", b.Name, err)
	}
	return h, nil
}

// requireKey lets only API keys into an endpoint for agents (MCP, A2A,
// AG-UI): a browser session has the web app (ADR 0009).
func requireKey(endpoint string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := identity.PrincipalFrom(r.Context())
		switch {
		case err != nil:
			api.WriteProblem(w, api.ProblemUnauthenticated, endpoint+" takes an API key (Authorization: Bearer)")
		case !p.ViaKey():
			api.WriteProblem(w, api.ProblemForbidden, endpoint+" takes an API key, not a browser session")
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// verified hands next only a request verify accepts: it reads the body
// within the route's limit (limitBody, before it; 413 over it), lets
// verify read it and gives next the same bytes. A limits.Refusal is 401.
func verified(verify func(*http.Request) error, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if _, over := errors.AsType[*http.MaxBytesError](err); over {
			api.WriteProblem(w, api.ProblemTooLarge, "the request body is too large")
			return
		}
		if err != nil {
			api.WriteProblem(w, api.ProblemInvalidRequest, "the request body could not be read")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := verify(r); err != nil {
			api.WriteProblem(w, api.ProblemUnauthenticated, "the request's signature does not verify")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// signedChecks are the checks of the signed routes against what their
// x-endpoints entry says of a request, by pattern: the contract's own
// check (check), on the contract with those routes as operations
// (api.SignedSpec), built once.
var signedChecks = sync.OnceValues(func() (signedRequests, error) {
	spec, err := api.SignedSpec()
	if err != nil {
		return nil, err
	}
	checked := *spec
	checked.OpenAPI = "3.0.3" // as limits.Contract checks
	out := signedRequests{}
	for _, e := range api.Endpoints(spec) {
		if e.Access != api.AccessSigned {
			continue
		}
		item := spec.Paths.Value(e.Path)
		op := item.GetOperation(e.Method)
		if err := limits.RequestKeywords(op); err != nil {
			return nil, fmt.Errorf("%s: %w", op.OperationID, err)
		}
		out[e.Pattern()] = func(next http.Handler) http.HandlerFunc {
			return limits.Check(&checked, e.Path, item, e.Method, op, next)
		}
	}
	return out, nil
})

// signedRequests are the checks of signed routes, by pattern.
type signedRequests map[string]func(http.Handler) http.HandlerFunc

// signed is next as the signed route pattern: its body read within its
// limit, verified, then checked against its x-endpoints entry; a request
// that breaks it is answered through problem (400, naming the field and
// the rule), as an operation is.
func (checks signedRequests) signed(
	pattern string, verify func(*http.Request) error, next http.Handler,
	problem func(http.ResponseWriter, *http.Request, error),
) (http.Handler, error) {
	if verify == nil {
		return nil, fmt.Errorf("%s is signed, and its endpoint has no Verify", pattern)
	}
	wrap := checks[pattern]
	if wrap == nil {
		return nil, fmt.Errorf("%s is signed, and the contract has no entry of it to check it against", pattern)
	}
	return limits.LimitBody(verified(verify, wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err, refused := limits.Refused(r.Context()); refused {
			problem(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})))), nil
}

// retries keeps the answers of retried requests (internal/app/idempotency)
// on the signed routes whose entry opts in (x-idempotent), inside their
// verification: an answer is replayed only to a request that verified.
type retries struct {
	// routes are the patterns that opt in, each with the field its answers
	// name their message in.
	routes map[string]string
	keep   func(http.Handler) http.Handler
}

// of is h, kept when pattern takes a key.
func (k retries) of(pattern string, h http.Handler) http.Handler {
	about, ok := k.routes[pattern]
	if k.keep == nil || !ok {
		return h
	}
	return idempotency.About(about, k.keep(h))
}

// coreEndpoints are the cores whose routes outside the contract the api
// mounts itself (api/core.yaml x-endpoints): identity's OAuth protocol
// endpoints (mountOAuth).
var coreEndpoints = []string{"identity"}

// moduleRoutes are routes without the cores' own.
func moduleRoutes(routes map[string][]api.Endpoint) map[string][]api.Endpoint {
	out := maps.Clone(routes)
	for _, core := range coreEndpoints {
		delete(out, core)
	}
	return out
}

// mountSignOn mounts what brings no session: what an identity provider
// posts, whose signature is its credential, and the OAuth endpoints.
func mountSignOn(mux *http.ServeMux, m modules, trusted []*net.IPNet, operations http.Handler, problem func(http.ResponseWriter, *http.Request, error)) {
	for _, path := range []string{logoutPath, acsPath} {
		mux.Handle("POST "+path, limits.LimitBody(auditing.WithRequest(trusted)(m.limits.Anonymous(operations))))
	}
	mountOAuth(mux, m, trusted, problem)
}

// mountOAuth mounts the OAuth endpoints MCP clients call themselves (docs/explanation/mcp-oauth.md, core.yaml x-endpoints with x-access open) and the discovery
// documents, outside the session and Origin checks and open to every site
// (a browser-based client too): no cookie is read, the client's secret or
// PKCE is its credential.
func mountOAuth(mux *http.ServeMux, m modules, trusted []*net.IPNet, problem func(http.ResponseWriter, *http.Request, error)) {
	for pattern, h := range identityhttp.OAuthEndpoints(m.identityParts.OAuth, problem) {
		h = anySite(limits.LimitBody(auditing.WithRequest(trusted)(m.limits.Anonymous(h))))
		_, path, _ := strings.Cut(pattern, " ")
		mux.Handle(pattern, h)
		mux.Handle("OPTIONS "+path, h)
	}
}
