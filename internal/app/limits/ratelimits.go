// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	kitratelimit "github.com/bds421/rho-kit/app/ratelimit/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	redisbudget "github.com/bds421/rho-kit/data/budget/redis/v2"
	kitbudget "github.com/bds421/rho-kit/data/v2/budget"
	budgetmemory "github.com/bds421/rho-kit/data/v2/budget/memory"
	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
	"github.com/bds421/rho-kit/httpx/v2/middleware/clientip"
	mwrl "github.com/bds421/rho-kit/httpx/v2/middleware/ratelimit"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// Every request counts once against the limit of who makes it, per
// minute: a person in a browser session PersonRate across all their
// sessions, an API key APIKeyRate, and anyone else (no session or key, or
// one that is not valid) AddressRate per client address. So people
// behind one address (an office's NAT) do not share a limit, and a flood
// of anonymous requests or of made-up credentials is limited per address
// (ADR 0021, docs/explanation/security.md). The web app makes about 20
// requests to load and 6 to 12 to open a channel, and about 10 for each
// message arriving in an open channel (its read mark and refetches), so
// three tabs on a busy channel stay near half of PersonRate.
//
// rho-kit's IP module counts the anonymous requests before anything else
// runs; a request that carries a credential (Credentialed) passes it
// uncounted and is counted after the credential is looked up (Identify).
// Before the lookup it takes one of its client address's FailureRate
// failures a minute, and gives it back once its person or key admits it,
// or when it was refused before any lookup (a foreign origin). A session
// or key that does not exist, a malformed header, a lookup that failed or
// was canceled, and a request over its person's or key's limit keep
// theirs, so neither made-up credentials nor a valid one hammering past
// its limit look up more than FailureRate a minute per address, sent one
// by one or all at once. FailureRate is AddressRate: a failed lookup is an
// anonymous request, so an address that spends it has spent its
// anonymous budget on failures alone.
//
// An address with no failures left is not shut out: its credentials are
// still looked up, at most CredentialAddressRate a minute, a valid one is
// served and a failed one refused until the minute ends. So one bad device
// or a stranger behind a carrier-grade NAT costs the people signed in
// behind it nothing, while the database answers a bounded number of
// lookups per address. The failures count in fixed minutes, so up to
// twice FailureRate land across a minute's end. A browser keeps a session
// cookie until its first expiry although the session may end earlier (idle,
// revoked, a guest's or a demo visit's end); identityhttp.Authenticate
// removes such a cookie, so it fails once.
//
// An MCP tool call's request counts once against its key, and each
// operation it makes once more (PerCall).
const (
	AddressRate   = 600
	PersonLimiter = "people"
	PersonRate    = 600
	APIKeyLimiter = "api-keys"
	APIKeyRate    = 600
	FailureRate   = AddressRate
	// CredentialAddressLimiter counts the lookups of an address with no
	// failures left.
	CredentialAddressLimiter = "credentials-per-address"
	CredentialAddressRate    = 12000
	// failuresPrefix keys in Redis each address's failures of the minute.
	failuresPrefix = "aiyori:credential-failures:"
	// limiterDownRetryAfter is the seconds a client waits when the limiter
	// cannot answer.
	limiterDownRetryAfter = 5
)

// The request limits as their RateLimit-Policy names them
// (draft-ietf-httpapi-ratelimit-headers, as rho-kit writes it).
var (
	addressPolicy = mwrl.Policy{Name: "address", Quota: AddressRate, Window: time.Minute}
	personPolicy  = mwrl.Policy{Name: "person", Quota: PersonRate, Window: time.Minute}
	keyPolicy     = mwrl.Policy{Name: "api-key", Quota: APIKeyRate, Window: time.Minute}
	lookupPolicy  = mwrl.Policy{Name: "credentials-per-address", Quota: CredentialAddressRate, Window: time.Minute}
	failurePolicy = mwrl.Policy{Name: "failed-sign-ins", Quota: FailureRate, Window: time.Minute}
)

// Limiters are the keyed limiters of the request limits, for serve to
// register beside rho-kit's IP module.
func Limiters(opts ...kitratelimit.Option) []kitapp.Module {
	return []kitapp.Module{
		kitratelimit.Keyed(PersonLimiter, PersonRate, time.Minute, opts...),
		kitratelimit.Keyed(APIKeyLimiter, APIKeyRate, time.Minute, opts...),
		kitratelimit.Keyed(CredentialAddressLimiter, CredentialAddressRate, time.Minute, opts...),
	}
}

// API are the limiters of the requests; with one left nil, what it would
// count passes.
type API struct {
	// Address is rho-kit's IP limiter: anonymous requests per client address.
	Address *mwrl.Limiter
	// People counts browser sessions by person, Keys API keys by key.
	People, Keys *mwrl.KeyedLimiter
	// Failures holds each client address's failed lookups of the minute: a
	// lookup takes one first, and a valid credential gives it back. Shared
	// by every replica, and counted by this one alone while the shared one
	// cannot answer, as rho-kit's limiters fall back (ADR 0021).
	Failures *kitbudget.Fallback
	// Lookups counts the lookups of an address with no failures left.
	Lookups *mwrl.KeyedLimiter
}

// APIOf are the limiters serve registered, with the failures in redis.
func APIOf(infra kitapp.Infrastructure, redis goredis.UniversalClient) API {
	return API{
		Address: kitratelimit.IPLimiter(infra),
		People:  kitratelimit.KeyedLimiter(infra, PersonLimiter),
		Keys:    kitratelimit.KeyedLimiter(infra, APIKeyLimiter),
		Failures: &kitbudget.Fallback{
			Shared: redisbudget.New(redis, FailureRate, time.Minute, redisbudget.WithKeyPrefix(failuresPrefix)),
			Local:  budgetmemory.New(FailureRate, time.Minute),
		},
		Lookups: kitratelimit.KeyedLimiter(infra, CredentialAddressLimiter),
	}
}

// Credentialed reports whether r carries a credential: an Authorization
// header (an API key, or a signed endpoint's token) or the session cookie.
// rho-kit's IP module passes such a request uncounted (WithExempt), so
// every route counts it after: Identify, or Anonymous for a route that
// looks up no session or key. It only looks at headers, as WithExempt
// requires.
func Credentialed(r *http.Request) bool {
	if r.Header.Get("Authorization") != "" {
		return true
	}
	_, err := r.Cookie(identityhttp.CookieName)
	return err == nil
}

// Identify authenticates a request (authenticate, identityhttp.Authenticate
// with the problem writer it is given) and counts it against who made it:
// a person's or a key's limit, else the client address's. A credentialed
// request takes one of its address's failures before the lookup.
func (l API) Identify(authenticate func(problem func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler,
	problem func(http.ResponseWriter, *http.Request, error),
) func(http.Handler) http.Handler {
	// A refused credential (a wrong key, a foreign origin) is anonymous; a
	// foreign origin is refused before any lookup.
	refused := func(w http.ResponseWriter, r *http.Request, err error) {
		switch {
		case errors.Is(err, identityhttp.ErrForeignOrigin):
			l.giveBack(r)
		case errors.Is(err, identity.ErrUnauthenticated) && spent(w, r):
			return
		}
		if l.anonymous(w, r) {
			problem(w, r, err)
		}
	}
	return func(next http.Handler) http.Handler {
		counted := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if l.caller(w, r) {
				next.ServeHTTP(w, r)
			}
		})
		identified := authenticate(refused)(counted)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !Credentialed(r) {
				identified.ServeHTTP(w, r)
				return
			}
			if taken, ok := l.takeFailure(w, r); ok {
				identified.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), takenKey{}, taken)))
			}
		})
	}
}

// Anonymous counts a credentialed request of a route that looks up no
// session or key (a signed endpoint, a provider's logout, the work role's
// internal routes) per client address, as the IP module counts the
// others.
func (l API) Anonymous(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.anonymous(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

// caller counts an authenticated request against its person or key, and
// one without a caller as anonymous. A caller its person or key admits
// gets its address's failure back. False when refused.
func (l API) caller(w http.ResponseWriter, r *http.Request) bool {
	p, err := identity.PrincipalFrom(r.Context())
	var admitted bool
	switch {
	case err != nil:
		return (!Credentialed(r) || !spent(w, r)) && l.anonymous(w, r)
	case p.ViaKey():
		admitted = l.allow(w, r, l.Keys, keyPolicy, p.KeyID.String(), "the API key is over its rate limit")
	default:
		admitted = l.allow(w, r, l.People, personPolicy, p.UserID.String(), "too many requests; try again shortly")
	}
	if admitted {
		l.giveBack(r)
	}
	return admitted
}

// anonymous counts a credentialed request per client address; one
// without a credential was counted by the IP module already.
func (l API) anonymous(w http.ResponseWriter, r *http.Request) bool {
	if l.Address == nil || !Credentialed(r) {
		return true
	}
	ip := l.Address.ClientIP(r)
	if ip == "" {
		noAddress(w)
		return false
	}
	return answer(w, r.Context(), l.Address.Allow, addressPolicy, ip, "too many requests from this address")
}

// takenKey holds in a request's context the failure it took.
type takenKey struct{}

// taken is the failure a request took before its lookup; its Refund gives
// it back at most once (rho-kit's Charge). A charge that was not allowed
// is an address with none left, whose RetryAfter answers its next failure.
type taken struct {
	charge kitbudget.Charge
}

// takeFailure takes one of the client address's failures before the
// lookup. An address with none left is looked up within its Lookups. Nil
// with true when nothing counts failures.
func (l API) takeFailure(w http.ResponseWriter, r *http.Request) (*taken, bool) {
	if l.Failures == nil {
		return nil, true
	}
	address := clientip.Key(l.clientAddress(r))
	if address == "" {
		noAddress(w)
		return nil, false
	}
	charge, err := l.Failures.Charge(r.Context(), address, 1)
	switch {
	case err != nil:
		limiterDown(w)
		return nil, false
	case !charge.Allowed && !l.allow(w, r, l.Lookups, lookupPolicy, address, "too many sign-in attempts from this address"):
		return nil, false
	}
	return &taken{charge: charge}, true
}

// spent answers 429 to a failed lookup of an address with no failures
// left; true when it did.
func spent(w http.ResponseWriter, r *http.Request) bool {
	t, _ := r.Context().Value(takenKey{}).(*taken)
	if t == nil || t.charge.Allowed {
		return false
	}
	tooMany(w, failurePolicy, t.charge.RetryAfter, "too many failed sign-ins from this address")
	return true
}

// giveBack returns the failure r took to the budget that took it: its
// credential was valid, or never looked up. It is written whether or not
// the client still waits, so a client that hangs up keeps nothing of its
// address's budget; should it be lost, the address has one failure fewer
// until the minute ends, which errs toward the limit.
func (l API) giveBack(r *http.Request) {
	t, _ := r.Context().Value(takenKey{}).(*taken)
	if t == nil || !t.charge.Allowed {
		return
	}
	_, _ = t.charge.Refund(context.WithoutCancel(r.Context()), 1)
}

// allow counts key against limiter; nil counts nothing.
func (l API) allow(w http.ResponseWriter, r *http.Request, limiter *mwrl.KeyedLimiter, policy mwrl.Policy, key, detail string) bool {
	if limiter == nil {
		return true
	}
	return answer(w, r.Context(), limiter.Allow, policy, key, detail)
}

// clientAddress is the client's address behind the trusted proxies, as
// the IP module reads it; the peer's without it.
func (l API) clientAddress(r *http.Request) string {
	if l.Address != nil {
		return l.Address.ClientIP(r)
	}
	return clientip.ClientIPWithTrustedProxies(r, nil)
}

// answer takes one request of key and answers 429 past the limit, 503
// when the limiter cannot say; true when the request may go on.
func answer(
	w http.ResponseWriter, ctx context.Context, allow func(context.Context, string) (bool, time.Duration, error), policy mwrl.Policy, key, detail string,
) bool {
	allowed, retryAfter, err := allow(ctx, key)
	switch {
	case err != nil:
		limiterDown(w)
	case !allowed:
		tooMany(w, policy, retryAfter, detail)
	}
	return err == nil && allowed
}

// tooMany answers 429 with the whole seconds until the limit admits the
// client again, rounded up as rho-kit's limiters round them: at least one;
// the RateLimit fields name the limit and that none of it is left.
func tooMany(w http.ResponseWriter, policy mwrl.Policy, retryAfter time.Duration, detail string) {
	seconds := max(int(math.Ceil(retryAfter.Seconds())), 1)
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	mwrl.SetPolicy(w.Header(), policy)
	mwrl.SetRemaining(w.Header(), policy, 0, time.Duration(seconds)*time.Second)
	api.WriteProblem(w, api.ProblemRateLimited, detail)
}

// WriteRefusal writes the refusals of rho-kit's IP limiter (its 400, 429 and
// 503) and of its in-flight limit (503) as problem details, as every
// refusal Aiyori counts itself, so a client sees one format whoever
// refused it. The kit sets Retry-After before it calls this; its 429 is
// the address's limit, which the RateLimit fields name.
func WriteRefusal(w http.ResponseWriter, _ *http.Request, status int, message string) {
	if status == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(w.Header().Get("Retry-After"))
		mwrl.SetPolicy(w.Header(), addressPolicy)
		mwrl.SetRemaining(w.Header(), addressPolicy, 0, time.Duration(max(seconds, 1))*time.Second)
	}
	api.WriteProblem(w, api.StatusProblem(status), message)
}

// noAddress answers a request whose client address could not be read, as
// rho-kit's IP middleware does (WriteRefusal): it cannot be counted, so it is
// refused.
func noAddress(w http.ResponseWriter) {
	WriteRefusal(w, nil, http.StatusBadRequest, "client address could not be determined")
}

// limiterDown answers a request the limiter could not judge: refused, as
// the kit's own limiters do, with a few seconds to come back after.
func limiterDown(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(limiterDownRetryAfter))
	api.WriteProblem(w, api.ProblemUnavailable, "rate limit unavailable")
}

// keyOf is the API key a request is authenticated by, if any.
func keyOf(r *http.Request) (string, bool) {
	p, err := identity.PrincipalFrom(r.Context())
	if err != nil || !p.ViaKey() {
		return "", false
	}
	return p.KeyID.String(), true
}

// PerCall are the limits each operation of an endpoint that counts per
// call (an MCP tool call) counts against: its key's. The endpoint takes
// keys only, so no operation inside it counts per address.
func (l API) PerCall() []kitmcp.CallLimit {
	if l.Keys == nil {
		return nil
	}
	return []kitmcp.CallLimit{kitmcp.LimitByKey(l.Keys, keyOf)}
}
