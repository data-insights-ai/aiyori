// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package idempotency makes the retry of a POST safe: a request with an
// Idempotency-Key, on an operation the contract gives one (ADR 0033),
// gets, within Keep, the answer the first request with the same key,
// caller, route and body got, instead of doing it twice (two messages for
// one post whose answer was lost). It is rho-kit's
// middleware on rho-kit's PostgreSQL store, whose table the database's
// migrations create in Schema; Sweep removes the expired keys.
package idempotency

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"
	mwidem "github.com/bds421/rho-kit/httpx/v2/middleware/idempotency"
	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Header is the request header a client names its key in.
const Header = "Idempotency-Key"

// Schema holds rho-kit's table of keys (migrations.Sets); Table names it.
const (
	Schema = "idempotency"
	Table  = Schema + ".idempotency_keys"
)

// Keep is how long a key holds its answer. lockFor is how long a request
// holds its key while it is answered: longer than any request may take
// (limits.RequestTimeout), short enough that a request lost with its
// replica frees its key soon.
const (
	Keep       = 24 * time.Hour
	lockFor    = 2 * time.Minute
	SweepEvery = 10 * time.Minute
)

// Caller names whom a request's key belongs to: keys are scoped per
// caller, so one caller's key never replays another's answer. "" leaves
// the request to the route as if it had no key (a request without a
// caller, which the operation refuses).
type Caller func(*http.Request) string

// Principal is the caller of an operation: its API key, or its person
// for a browser session.
func Principal(r *http.Request) string {
	p, err := identity.PrincipalFrom(r.Context())
	switch {
	case err != nil:
		return ""
	case p.ViaKey():
		return "key:" + p.KeyID.String()
	default:
		return "person:" + p.UserID.String()
	}
}

// Route is the caller of a signed endpoint, which has no principal: the
// route itself, which names the webhook whose token verified it.
func Route(r *http.Request) string { return "route:" + r.URL.Path }

// Middleware keeps the answers of the requests with a key, per caller;
// its own refusals are problems (refusal).
// A 429 or a 5xx is not kept: its retry runs again.
func Middleware(store kitidem.Store, caller Caller, logger *slog.Logger) func(http.Handler) http.Handler {
	kit := mwidem.Middleware(store,
		mwidem.WithUserExtractor(func(r *http.Request) string { return caller(r) }),
		mwidem.WithOptionalKey(), mwidem.WithTTL(Keep), mwidem.WithLockTTL(lockFor),
		mwidem.WithUncachedStatuses(http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout),
		mwidem.WithLogger(logger), mwidem.WithRefusal(refusal),
	)
	return func(next http.Handler) http.Handler {
		kept := kit(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(Header) == "" || caller(r) == "" {
				next.ServeHTTP(w, r)
				return
			}
			kept.ServeHTTP(w, r)
		})
	}
}

// Keyed are the routes, as http.ServeMux patterns under base, whose
// operation in spec takes an Idempotency-Key (the bundle adds it by the
// contract's rule, internal/module/cmd/modgen), each with the field of
// its answer that names the message the answer is about (x-idempotent),
// or for a create kept by its id "get ", its read's operationId and
// path pattern (readPrefix), "" for an answer about no message.
func Keyed(spec *openapi3.T, base string) map[string]string {
	out := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Parameters.GetByInAndName(openapi3.ParameterInHeader, Header) == nil {
				continue
			}
			about, _ := op.Extensions["x-idempotent"].(string)
			if read, ok := strings.CutPrefix(about, readPrefix); ok {
				id, path := readOf(spec, read)
				about = readPrefix + id + " " + base + path
			}
			out[method+" "+base+path] = about
		}
	}
	return out
}

// readOf is the operationId, as the parsed spec spells it (its first
// letter upper case), and path of the GET the contract names id, which
// the bundle checked exists (internal/module/cmd/modgen).
func readOf(spec *openapi3.T, id string) (string, string) {
	for path, item := range spec.Paths.Map() {
		if item.Get != nil && strings.EqualFold(item.Get.OperationID, id) {
			return item.Get.OperationID, path
		}
	}
	return "", ""
}

// About is next for a route whose answers are about the message in their
// field: a kept answer records it (Kept.Set).
func About(field string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(api.WithPosting(api.WithUnkept(withAbout(r.Context(), field)))))
	})
}

// Routed serves the routes of keyed through keep, each About its field,
// and every other request through next. A request unkeyed reports true
// for goes to next before keep takes its key's lock, which records who
// asked: nothing of it is kept, not even while it is answered.
func Routed(keyed map[string]string, keep func(http.Handler) http.Handler, next http.Handler, unkeyed func(*http.Request) bool) http.Handler {
	mux := http.NewServeMux()
	kept := keep(next)
	if unkeyed != nil {
		keeping := kept
		kept = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if unkeyed(r) {
				next.ServeHTTP(w, r)
				return
			}
			keeping.ServeHTTP(w, r)
		})
	}
	for p, about := range keyed {
		mux.Handle(p, About(about, kept))
	}
	mux.Handle("/", next)
	return mux
}

// Sweep removes the expired keys every SweepEvery; rho-kit's PostgreSQL
// store keeps them until then.
func Sweep(store *Kept, logger *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, SweepEvery, func(ctx context.Context) {
			n, err := store.DeleteExpired(ctx)
			if err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "idempotency sweep", slog.Any("error", err))
			}
			if n > 0 {
				logger.LogAttrs(ctx, slog.LevelDebug, "idempotency sweep", slog.Int64("removed", n))
			}
		})
	}
}

// refusal answers the middleware's own refusals as problems of Aiyori's
// types (docs/reference/problems.md), not in rho-kit's envelope.
func refusal(w http.ResponseWriter, _ *http.Request, status int, reason mwidem.Reason) {
	switch reason {
	case mwidem.ReasonInFlight:
		api.WriteProblem(w, api.ProblemIdempotencyInFlight, "a request with this Idempotency-Key is still being answered")
	case mwidem.ReasonReused:
		api.WriteProblem(w, api.ProblemIdempotencyReused, "this Idempotency-Key was used on this route with a different body")
	case mwidem.ReasonTooLarge:
		api.WriteProblem(w, api.ProblemTooLarge, "a request with an Idempotency-Key has a body of at most 1 MiB")
	case mwidem.ReasonKeyMissing, mwidem.ReasonKeyInvalid:
		api.WriteProblem(w, api.ProblemInvalidRequest, "Idempotency-Key: one printable key of at most 255 characters")
	case mwidem.ReasonBodyUnreadable:
		api.WriteProblem(w, api.ProblemInvalidRequest, "the body of a request with an Idempotency-Key could not be read")
	case mwidem.ReasonUnauthenticated, mwidem.ReasonHeaderInvalid:
		api.WriteProblem(w, api.ProblemInvalidRequest, "a request with an Idempotency-Key needs a caller and valid headers")
	default:
		api.WriteProblem(w, api.StatusProblem(status), "")
	}
}
