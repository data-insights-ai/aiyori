// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// WorkBuild builds what a module runs in the work role, on that role's
// core.
type WorkBuild func(core Core) (Work, error)

// Work is what a module runs in the work role.
type Work struct {
	// Register adds the module's queues, workers and periodic jobs to the
	// work role's River client, which leads.
	Register func(*periodic.Registry)
	// Cleanups are the periodic tasks Register adds that delete data at its
	// time to live: they run while the module is switched off too.
	Cleanups []string
	// Use hands the module that client once it is built.
	Use func(*river.Client[pgx.Tx])
	// Ports are the core ports the module implements in the work role
	// (chat's answer queue, which opens an observer's answer; custom emoji).
	// A work of ports alone sets neither Register nor Use.
	Ports Ports
	// Skills are the skills (assistant module) in the work role, which
	// Core.Skills hands the connectors module's importer, as
	// Provides.Skills in the api.
	Skills Skills
	// Texts are what it lets chat's search find in the work role, where
	// assistants search, as Provides.Texts in the api.
	Texts search.Texts
	// Offers is the service the work of the modules that need this one
	// calls in the work role (Module.Needs, Core.Needed), as Provides.Offers
	// in the api.
	Offers any
}

// BuiltWork is a module's work in the work role, by the module's name.
type BuiltWork struct {
	Name string
	Work
}

// BuildWork configures and builds what the modules with work run in the
// work role, each after the modules it needs, whose work's Offers it gets
// (Core.Needed; nil for a needed module without work); the result keeps
// the list's order. It fails with every error.
func BuildWork(modules []Module, env *Env, core Core) ([]BuiltWork, error) {
	builds := make([]WorkBuild, len(modules))
	for i, m := range modules {
		if m.Work != nil {
			builds[i] = m.Work(env)
		}
	}
	if err := env.Err(); err != nil {
		return nil, err
	}
	out, errs := inOrder(modules, core, func(i int) bool { return builds[i] == nil }, func(i int, c Core) (BuiltWork, any, error) {
		w, err := builds[i](c)
		switch {
		case err != nil:
			return BuiltWork{}, nil, err
		case (w.Register == nil) != (w.Use == nil):
			return BuiltWork{}, nil, errors.New("its work needs Register and Use together")
		case w.Register == nil && w.Ports == (Ports{}) && w.Offers == nil && w.Texts == nil:
			return BuiltWork{}, nil, errors.New("its work has no jobs, no ports, no offer and no texts")
		}
		return BuiltWork{Name: modules[i].Name, Work: w}, w.Offers, nil
	})
	return out, errors.Join(errs...)
}

// Endpoint answers a module's routes outside the contract, which its
// fragment lists under x-endpoints with their body limits, streams and
// access (x-access), and the api mounts it on each as its access says:
//   - key (MCP, A2A, AG-UI): behind the api's authentication, a browser
//     session refused; it answers by calling the contract's operations,
//     each as its own request (Calls), so the scopes, a key's channels, the
//     limits and the services decide as over HTTP;
//   - signed (an incoming webhook, another workspace, a meeting tool): with its body
//     limit and no authentication; the api runs Verify on it first, so no
//     unverified request reaches the handler;
//   - internal (a sandbox run's files): on the api's internal port, for the
//     work role's certificate alone, unseen by the Caddyfile and the rules.
type Endpoint struct {
	// Name is what a refused request is told takes an API key ("the MCP
	// endpoint").
	Name string
	// PerCall counts each operation the endpoint calls against the key's
	// rate limit (Calls.Limits), beside the request itself.
	PerCall bool
	// Serve builds the endpoint once the api's operations are built, after
	// the modules.
	Serve func(Calls) (http.Handler, error)
	// Verify checks a request of a signed route before Serve's handler gets
	// it: its body is read within the route's limit and readable again
	// after. An error is 401. The api refuses a signed route without it.
	Verify func(*http.Request) error
}

// Calls is what the api hands an endpoint to call its operations with.
type Calls struct {
	// Operations answers the contract's operations, behind the api's
	// authentication: the caller's context carries its principal.
	Operations http.Handler
	// Limits are the rate limits each call counts against, for an endpoint
	// with PerCall; none without limiters.
	Limits []kitmcp.CallLimit
	// Timeout bounds one operation that moves no file, as the api bounds an
	// ordinary request.
	Timeout time.Duration
	// Version is the running release; "" when unknown.
	Version string
	// Problem answers an error as the api answers an operation's: its
	// status and detail by the core's and every module's Status and
	// Detail, as application/problem+json, logged.
	Problem func(http.ResponseWriter, *http.Request, error)
	// Open says whether an operation, by its id (searchGifs), takes calls
	// now: false while an admin switched its module off, so an endpoint
	// does not offer it. nil: every one.
	Open func(operation string) bool
	// InsufficientScope is the WWW-Authenticate value of a 403 for a
	// connected tool (docs/explanation/mcp-oauth.md) whose call needs scopes its grant lacks,
	// naming every scope it would need (rho-kit's oauth2 server); nil
	// without the authorization server.
	InsufficientScope func(scopes []string) string
}

// Limiter bounds how often a key may act: rho-kit's keyed rate limiter.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Limit is one keyed limiter a module declares (Module.Limits): at most
// Count actions per Window for one key; more are answered 429. Its Name is
// unique among all modules' limits. Work: the work role counts it too, in
// the same Redis, whose ACL grants the work login exactly the keys of
// these limiters (deploy/compose/secrets.sh).
type Limit struct {
	Name   string
	Count  int
	Window time.Duration
	Work   bool
}

// LimiterOf is the api's keyed limiter name (Core.Limiter): none in a core
// without limiters (a test's fakes), and an error for a name the api has
// not registered, so a module never runs unlimited by a typo.
func (c Core) LimiterOf(name string) (Limiter, error) {
	if c.Limiter == nil {
		return nil, nil
	}
	if l := c.Limiter(name); l != nil {
		return l, nil
	}
	return nil, fmt.Errorf("the api registers no keyed limiter %q", name)
}
