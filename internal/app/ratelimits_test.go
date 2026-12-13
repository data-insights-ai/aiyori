// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	kitapp "github.com/bds421/rho-kit/app/v2"
	kitbudget "github.com/bds421/rho-kit/data/v2/budget"
	budgetmemory "github.com/bds421/rho-kit/data/v2/budget/memory"
	mwrl "github.com/bds421/rho-kit/httpx/v2/middleware/ratelimit"
	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

// limitedWorld is keyWorld behind the request limits as serve stacks
// them: rho-kit's IP middleware, passing credentialed requests on
// uncounted, before the routes. Every request comes from one address.
type limitedWorld struct {
	keyWorld
}

// newLimitedWorld limits anonymous requests per address to address, and
// people, keys and failed lookups per address to the rest, each a minute.
func newLimitedWorld(t *testing.T, address, person, key, failures int) limitedWorld {
	t.Helper()
	w := newKeyWorld(t)
	ip := mwrl.NewLimiter(address, time.Minute, mwrl.WithExempt(limits.Credentialed), mwrl.WithErrorWriter(limits.WriteRefusal))
	w.app.handler = mwrl.Middleware(ip)(w.app.limited(t, limits.API{
		Address: ip, People: mwrl.NewKeyedLimiter(person, time.Minute), Keys: mwrl.NewKeyedLimiter(key, time.Minute),
		Failures: &kitbudget.Fallback{Shared: budgetmemory.New(int64(failures), time.Minute, budgetmemory.WithoutSweeper())},
		Lookups:  mwrl.NewKeyedLimiter(100, time.Minute),
	}))
	return limitedWorld{keyWorld: w}
}

// browser is a new browser session of user: its cookie's token.
func (w limitedWorld) browser(t *testing.T, user uuid.UUID) string {
	t.Helper()
	token, hash, err := identity.NewToken(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := w.accounts.InsertSession(t.Context(), identity.Session{ID: uuid.NewV7(), TokenHash: hash, UserID: user, UserAgent: "test",
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return token
}

// me asks who is signed in, with a session cookie, an Authorization
// header or neither, and returns the status.
func (w limitedWorld) me(t *testing.T, cookie, authorization string) int {
	t.Helper()
	return w.get(t, "/me", cookie, authorization)
}

// get reads path of the API as me does.
func (w limitedWorld) get(t *testing.T, path, cookie, authorization string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1"+path, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: identityhttp.CookieName, Value: cookie})
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
	if rec.Code == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
	// Whoever refused it, the kit's IP limiter or Aiyori's own, a refusal
	// is problem details.
	if rec.Code == http.StatusTooManyRequests && rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("429 as %q, not problem details", rec.Header().Get("Content-Type"))
	}
	return rec.Code
}

// Three people signed in behind one address each have their own limit,
// across their sessions, while the address's anonymous budget is spent.
func TestPeopleBehindOneAddressAreNotLimitedTogether(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 1, 3, 100, 100)
	if code := w.me(t, "", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	for _, p := range []uuid.UUID{w.owner, w.bob, w.person(t, "Cy")} {
		laptop, phone := w.browser(t, p), w.browser(t, p)
		for i, token := range []string{laptop, phone, laptop} {
			if code := w.me(t, token, ""); code != http.StatusOK {
				t.Fatalf("person %s, request %d: %d", p, i, code)
			}
		}
		if code := w.me(t, phone, ""); code != http.StatusTooManyRequests {
			t.Errorf("person %s over their limit: %d", p, code)
		}
	}
}

// Requests without a credential share their address's limit; a person
// behind that address keeps theirs.
func TestAnAnonymousFloodIsLimitedPerAddress(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 3, 100, 100, 100)
	for i := range 3 {
		if code := w.me(t, "", ""); code != http.StatusUnauthorized {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if code := w.me(t, "", ""); code != http.StatusTooManyRequests {
		t.Errorf("over the address's limit: %d", code)
	}
	if code := w.me(t, w.browser(t, w.bob), ""); code != http.StatusOK {
		t.Errorf("a person behind the flooded address: %d", code)
	}
}

// A cookie or a key that is not valid is anonymous: it counts against its
// address, whose budget it shares with requests that carry none.
func TestInvalidCredentialsCountPerAddress(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 3, 100, 100, 100)
	type credential struct{ cookie, authorization string }
	for i, c := range []credential{{"made-up", ""}, {"", "Bearer aiy_made-up"}, {"", "Basic YTpi"}} {
		if code := w.me(t, c.cookie, c.authorization); code != http.StatusUnauthorized {
			t.Fatalf("invalid credential %d: %d", i, code)
		}
	}
	for _, c := range []credential{{"made-up", ""}, {"", "Bearer aiy_made-up"}, {"", ""}} {
		if code := w.me(t, c.cookie, c.authorization); code != http.StatusTooManyRequests {
			t.Errorf("%+v over the address's limit: %d", c, code)
		}
	}
	if code := w.me(t, w.browser(t, w.bob), ""); code != http.StatusOK {
		t.Errorf("a person behind the address: %d", code)
	}
}

// A valid credential's lookup costs its address nothing: a NAT's people
// never spend the budget of failed lookups.
func TestValidCredentialsSpendNoLookupBudget(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 100, 100, 100, 1)
	session := w.browser(t, w.bob)
	for i := range 5 {
		if code := w.me(t, session, ""); code != http.StatusOK {
			t.Fatalf("session, request %d: %d", i, code)
		}
		if code := w.get(t, "/users", "", "Bearer "+w.adminToken); code != http.StatusOK {
			t.Fatalf("key, request %d: %d", i, code)
		}
	}
}

// Failed lookups count per address. Past them the address is not shut out:
// its people's sessions are still looked up and served, while made-up
// credentials are refused.
func TestAnAddressWithoutFailuresLeftKeepsItsPeople(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 100, 100, 100, 2)
	session := w.browser(t, w.bob)
	if code := w.me(t, "made-up", ""); code != http.StatusUnauthorized {
		t.Fatalf("an unknown session: %d", code)
	}
	if code := w.get(t, "/users", "", "Bearer aiy_made-up"); code != http.StatusUnauthorized {
		t.Fatalf("an unknown key: %d", code)
	}
	for _, c := range []struct{ cookie, authorization string }{{"", "x"}, {"made-up", ""}} {
		if code := w.me(t, c.cookie, c.authorization); code != http.StatusTooManyRequests {
			t.Errorf("%+v past the failures: %d", c, code)
		}
	}
	if code := w.me(t, session, ""); code != http.StatusOK {
		t.Errorf("a valid session of the address without failures left: %d", code)
	}
	if code := w.me(t, "", ""); code != http.StatusUnauthorized {
		t.Errorf("no credential, no lookup: %d", code)
	}
}

// A browser's change from another origin is refused before any lookup:
// it counts per address, as anonymous, and fails no lookup.
func TestAForeignOriginCountsPerAddress(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 2, 100, 100, 1)
	session := w.browser(t, w.bob)
	for i, want := range []int{http.StatusForbidden, http.StatusForbidden, http.StatusTooManyRequests} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/channels", strings.NewReader(`{"name":"x","kind":"public"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://evil.example")
		req.AddCookie(&http.Cookie{Name: identityhttp.CookieName, Value: session})
		rec := httptest.NewRecorder()
		requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("request %d: %d, want %d", i, rec.Code, want)
		}
	}
	if code := w.me(t, session, ""); code != http.StatusOK {
		t.Errorf("the session reading after its address's refusals: %d", code)
	}
}

// An API key counts per key: one key over its limit leaves another key
// of the same account and address its own.
func TestAnAPIKeyCountsPerKey(t *testing.T) {
	t.Parallel()
	w := newLimitedWorld(t, 1, 1, 2, 100)
	for range 2 {
		if code := w.get(t, "/users", "", "Bearer "+w.adminToken); code != http.StatusOK {
			t.Fatalf("within the key's limit: %d", code)
		}
	}
	if code := w.get(t, "/users", "", "Bearer "+w.adminToken); code != http.StatusTooManyRequests {
		t.Errorf("over the key's limit: %d", code)
	}
	if code := w.get(t, "/users", "", "Bearer "+w.fullKey(t)); code != http.StatusOK {
		t.Errorf("another key: %d", code)
	}
}

// An MCP request counts once against its key, and each operation a tool
// call makes once more.
func TestAnMCPCallCountsItsRequestAndEachOperation(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	w.app.handler = w.app.limited(t, limits.API{Keys: mwrl.NewKeyedLimiter(4, time.Minute)})
	if code, out := w.rpc(t, "Bearer "+w.adminToken, "tools/list", map[string]any{}); code != http.StatusOK {
		t.Fatalf("tools/list: %d %v", code, out)
	}
	if got := w.tool(t, w.adminToken, "call_api", map[string]any{"operation": "listUsers"}); got["error"] != nil {
		t.Fatalf("within the limit: %v", got)
	}
	got := w.tool(t, w.adminToken, "call_api", map[string]any{"operation": "listUsers"})
	if msg, _ := got["error"].(string); !strings.Contains(msg, "rate limit") {
		t.Errorf("the fifth count, the second call's operation: %v", got)
	}
	if code, _ := w.rpc(t, "Bearer "+w.adminToken, "tools/list", map[string]any{}); code != http.StatusTooManyRequests {
		t.Errorf("the next request: %d", code)
	}
}

// Every keyed limiter a module asks the core for is one serve registers
// (WithModuleLimiters, Keyed):
// a module's build fails on any other (module.Core.LimiterOf), and the
// modules ask for theirs.
func TestEveryLimiterAModuleUsesIsRegistered(t *testing.T) {
	t.Parallel()
	asked := map[string]bool{}
	core := moduletest.Core(t)
	core.Message = chathttp.ToMessage
	registered := limits.Keyed(withTestLimiters(t, kitapp.TestInfrastructure()))
	core.Limiter = func(name string) module.Limiter {
		asked[name] = true
		return registered(name)
	}
	if _, err := module.BuildAll(featurestest.List(), &module.Env{}, core); err != nil {
		t.Fatal(err)
	}
	if len(asked) == 0 {
		t.Fatal("no module asked for a limiter")
	}
}

// withTestLimiters is infra with the keyed limiters serve registers
// (WithModuleLimiters), started as the kit starts them.
func withTestLimiters(t testing.TB, infra kitapp.Infrastructure) kitapp.Infrastructure {
	t.Helper()
	limiters, err := startedLimiters()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range limiters {
		l.Populate(&infra)
	}
	return infra
}

// startedLimiters are moduleLimiters, started once for the test binary as
// serve starts them once a process: each limiter reports its keys to the
// default Prometheus registry by its name, and a second one of a name
// makes every gather of it fail (the realtime node's first among them).
var startedLimiters = sync.OnceValues(func() ([]kitapp.Module, error) {
	limiters := limits.ModuleLimiters(featurestest.List())
	mc, err := kitapp.TestModuleContext(limiters...)
	if err != nil {
		return nil, err
	}
	for _, l := range limiters {
		if err := l.Init(context.Background(), mc); err != nil {
			return nil, err
		}
	}
	return limiters, nil
})

// A module's limit is registered by its name, which reports to Prometheus
// as that name too: two of one name would fail the api at start.
func TestTheModulesLimitsHaveNamesOfTheirOwn(t *testing.T) {
	t.Parallel()
	owner := map[string]string{}
	for _, m := range features.List() {
		for _, l := range m.Limits {
			if other, taken := owner[l.Name]; taken {
				t.Errorf("modules %s and %s both declare the limit %q", other, m.Name, l.Name)
			}
			owner[l.Name] = m.Name
		}
	}
	if len(owner) == 0 {
		t.Fatal("no module declares a limit")
	}
}
