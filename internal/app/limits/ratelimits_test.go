// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	kitbudget "github.com/bds421/rho-kit/data/v2/budget"
	budgetmemory "github.com/bds421/rho-kit/data/v2/budget/memory"
	mwrl "github.com/bds421/rho-kit/httpx/v2/middleware/ratelimit"

	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// A limiter that cannot answer refuses the request and says when to come
// back.
func TestALimiterThatFailsRefusesWithRetryAfter(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	limiterDown(rec)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != strconv.Itoa(limiterDownRetryAfter) {
		t.Errorf("limiter down: %d %v", rec.Code, rec.Header())
	}
}

// Retry-After is the whole seconds until the limit admits the client
// again, rounded up as rho-kit rounds them, and at least one; the
// RateLimit fields name the limit and that none of it is left until then.
func TestRetryAfterIsRoundedUp(t *testing.T) {
	t.Parallel()
	for wait, want := range map[time.Duration]string{1400 * time.Millisecond: "2", 2 * time.Second: "2", 0: "1", -time.Second: "1"} {
		rec := httptest.NewRecorder()
		tooMany(rec, personPolicy, wait, "x")
		if got := rec.Header().Get("Retry-After"); rec.Code != http.StatusTooManyRequests || got != want {
			t.Errorf("%v: %d Retry-After %s, want %s", wait, rec.Code, got, want)
		}
		if got := rec.Header().Get("RateLimit"); got != `"person";r=0;t=`+want || rec.Header().Get("RateLimit-Policy") != `"person";q=600;w=60` {
			t.Errorf("%v: RateLimit %s, policy %s", wait, got, rec.Header().Get("RateLimit-Policy"))
		}
	}
}

// The IP limiter's 429 names the address's limit as well.
func TestTheAddressLimitNamesItself(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	rec.Header().Set("Retry-After", "7")
	WriteRefusal(rec, nil, http.StatusTooManyRequests, "too many requests")
	if rec.Header().Get("RateLimit") != `"address";r=0;t=7` || rec.Header().Get("RateLimit-Policy") != `"address";q=600;w=60` {
		t.Errorf("%v", rec.Header())
	}
}

// A credentialed request whose client address cannot be read cannot be
// counted: it is refused with 400 before its lookup, as rho-kit's IP
// middleware refuses one without a credential.
func TestACredentialWithoutAnAddressIsRefused(t *testing.T) {
	t.Parallel()
	identify := API{Failures: failures(1)}.Identify(lookup(nil, nil), nil)
	r := credentialed(t, true)
	r.RemoteAddr = ""
	if got := serve(identify, r); got != http.StatusBadRequest {
		t.Errorf("no address: %d", got)
	}
}

func TestWithoutLimitersNothingIsCounted(t *testing.T) {
	t.Parallel()
	if l := (API{}).PerCall(); len(l) != 0 {
		t.Errorf("%d MCP limits without limiters", len(l))
	}
	if got := serve(API{}.Anonymous, credentialed(t, true)); got != http.StatusNoContent {
		t.Errorf("anonymous without a limiter: %d", got)
	}
}

// An Authorization header or the session cookie is a credential; other
// cookies are not.
func TestCredentialedLooksAtTheHeadersOnly(t *testing.T) {
	t.Parallel()
	other := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	other.AddCookie(&http.Cookie{Name: "theme", Value: "dark"})
	for name, c := range map[string]struct {
		r    *http.Request
		want bool
	}{
		"none": {httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), false}, "another cookie": {other, false},
		"session": {credentialed(t, false), true}, "key": {credentialed(t, true), true},
	} {
		if got := Credentialed(c.r); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A route that looks up no credential counts a request that carries one
// per address, as the IP middleware counts those without: together they
// share the address's budget.
func TestARouteWithoutLookupCountsCredentialsPerAddress(t *testing.T) {
	t.Parallel()
	ip := mwrl.NewLimiter(2, time.Minute, mwrl.WithExempt(Credentialed))
	route := func(next http.Handler) http.Handler { return mwrl.Middleware(ip)(API{Address: ip}.Anonymous(next)) }
	for i, r := range []*http.Request{credentialed(t, true), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)} {
		if got := serve(route, r); got != http.StatusNoContent {
			t.Fatalf("request %d: %d", i, got)
		}
	}
	for i, r := range []*http.Request{credentialed(t, false), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)} {
		if got := serve(route, r); got != http.StatusTooManyRequests {
			t.Errorf("request %d over the budget: %d", i, got)
		}
	}
}

// credentialed is a request with a key header, or the session cookie.
func credentialed(t *testing.T, key bool) *http.Request {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	if key {
		r.Header.Set("Authorization", "Bearer token")
	} else {
		r.AddCookie(&http.Cookie{Name: identityhttp.CookieName, Value: "token"})
	}
	return r
}

// serve answers r through middleware around a handler that answers 204.
func serve(middleware func(http.Handler) http.Handler, r *http.Request) int {
	rec := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, r)
	return rec.Code
}

// Each credential takes its address's failure before the lookup, so made-up
// ones sent all at once reach the database no more often than one by one:
// its failures, then its lookups once they are spent.
func TestConcurrentMadeUpCredentialsStayWithinTheFailures(t *testing.T) {
	t.Parallel()
	var calls atomic.Int64
	identify := API{Failures: failures(5), Lookups: mwrl.NewKeyedLimiter(3, time.Minute)}.Identify(lookup(&calls, identity.ErrUnauthenticated), writeStatus)
	var refused atomic.Int64
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if serve(identify, credentialed(t, true)) == http.StatusTooManyRequests {
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 8 || refused.Load() != 15 {
		t.Errorf("%d lookups, %d refused; want 8 and 15", calls.Load(), refused.Load())
	}
}

// A lookup that fails or is canceled keeps its failure; a valid credential,
// and one refused before any lookup (a foreign origin), give it back. With
// one failure and one lookup past it, a kept failure leaves the next valid
// credentials one lookup: the second is refused.
func TestOnlyAValidOrUnlookedCredentialGivesItsFailureBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"valid":          {nil, http.StatusNoContent},
		"foreign origin": {identityhttp.ErrForeignOrigin, http.StatusNoContent},
		"made up":        {identity.ErrUnauthenticated, http.StatusTooManyRequests},
		"canceled":       {context.Canceled, http.StatusTooManyRequests},
		"store down":     {errors.New("connection refused"), http.StatusTooManyRequests},
	} {
		l := API{Failures: failures(1), Lookups: mwrl.NewKeyedLimiter(1, time.Minute)}
		serve(l.Identify(lookup(nil, c.err), writeStatus), credentialed(t, false))
		valid := l.Identify(lookup(nil, nil), writeStatus)
		serve(valid, credentialed(t, false))
		if got := serve(valid, credentialed(t, false)); got != c.want {
			t.Errorf("%s: the third request answered %d, want %d", name, got, c.want)
		}
	}
}

// A valid credential over its person's limit keeps its failure, so hammering
// past the limit costs lookups as made-up credentials do: once the address
// has none left, past its lookups the request is refused before one.
func TestAPersonOverTheirLimitKeepsTheFailure(t *testing.T) {
	t.Parallel()
	var calls atomic.Int64
	identify := API{Failures: failures(1), People: mwrl.NewKeyedLimiter(1, time.Minute), Lookups: mwrl.NewKeyedLimiter(1, time.Minute)}.
		Identify(lookup(&calls, nil), writeStatus)
	for i, want := range []int{http.StatusNoContent, http.StatusTooManyRequests, http.StatusTooManyRequests, http.StatusTooManyRequests} {
		if got := serve(identify, credentialed(t, false)); got != want {
			t.Errorf("request %d: %d, want %d", i, got, want)
		}
	}
	if calls.Load() != 3 {
		t.Errorf("%d lookups, want 3: the fourth is refused before it", calls.Load())
	}
}

// An address with no failures left is not shut out: a valid credential is
// still looked up and served, a failed one refused.
func TestAnAddressWithoutFailuresLeftServesValidCredentials(t *testing.T) {
	t.Parallel()
	l := API{Failures: failures(1), Lookups: mwrl.NewKeyedLimiter(100, time.Minute)}
	madeUp, valid := l.Identify(lookup(nil, identity.ErrUnauthenticated), writeStatus), l.Identify(lookup(nil, nil), writeStatus)
	for i, c := range []struct {
		identify func(http.Handler) http.Handler
		want     int
	}{{madeUp, http.StatusUnauthorized}, {madeUp, http.StatusTooManyRequests}, {valid, http.StatusNoContent}, {madeUp, http.StatusTooManyRequests}} {
		if got := serve(c.identify, credentialed(t, true)); got != c.want {
			t.Errorf("request %d: %d, want %d", i, got, c.want)
		}
	}
}

// While the shared failures cannot answer, this replica counts them alone:
// a valid session is served, and made-up credentials meet the local limit.
func TestAFailingBudgetFallsBackToThisReplica(t *testing.T) {
	t.Parallel()
	l := API{Failures: &kitbudget.Fallback{Shared: brokenBudget{}, Local: memoryFailures(1)}, Lookups: mwrl.NewKeyedLimiter(100, time.Minute)}
	if got := serve(l.Identify(lookup(nil, nil), writeStatus), credentialed(t, false)); got != http.StatusNoContent {
		t.Errorf("a valid session with the budget down: %d", got)
	}
	madeUp := l.Identify(lookup(nil, identity.ErrUnauthenticated), writeStatus)
	for i, want := range []int{http.StatusUnauthorized, http.StatusTooManyRequests} {
		if got := serve(madeUp, credentialed(t, true)); got != want {
			t.Errorf("made-up credential %d with the budget down: %d, want %d", i, got, want)
		}
	}
}

// brokenBudget is a shared budget that cannot answer.
type brokenBudget struct{}

func (brokenBudget) Consume(context.Context, string, int64) (bool, int64, time.Duration, error) {
	return false, 0, 0, errors.New("redis down")
}

func (brokenBudget) Peek(context.Context, string) (int64, error) {
	return 0, errors.New("redis down")
}

// failures is a budget of n failed lookups a minute per address, as
// APIOf joins it, with the shared one in memory.
func failures(n int64) *kitbudget.Fallback {
	return &kitbudget.Fallback{Shared: memoryFailures(n)}
}

// memoryFailures is n failed lookups a minute per address in memory.
func memoryFailures(n int64) *budgetmemory.Budget {
	return budgetmemory.New(n, time.Minute, budgetmemory.WithoutSweeper())
}

// lookup is an authentication that counts its lookups in calls and
// answers each with err (refused), or with one caller when err is nil.
func lookup(calls *atomic.Int64, err error) func(func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler {
	caller := identity.Principal{UserID: uuid.NewV7()}
	return func(refused func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls != nil {
					calls.Add(1)
				}
				if err != nil {
					refused(w, r, err)
					return
				}
				next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), caller)))
			})
		}
	}
}

// writeStatus answers a refused credential with 401 or 403.
func writeStatus(w http.ResponseWriter, _ *http.Request, err error) {
	if errors.Is(err, identityhttp.ErrForeignOrigin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}
