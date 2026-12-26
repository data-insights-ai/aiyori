// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package unrecorded serves the one request that must not say who made it:
// a ballot of an anonymous poll in an end-to-end encrypted channel
// (docs/reference/anonymous-ballots.md). It stands outside rho-kit's
// stack, so the request reaches no access log, metric, trace, request id
// or per-address limit, refuses one that names its sender, and logs a
// failure without the request. What the network shows (the address and the
// time of the connection) it cannot hide.
package unrecorded

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
)

// Path is where a ballot is posted.
const Path = api.BasePath + "/anonymous-ballots"

const (
	// maxBody bounds a ballot, about 1.5 KB of JSON.
	maxBody = 8 << 10
	timeout = 10 * time.Second
	// atOnce bounds the ballots an api replica checks at once, in place of
	// a limit per address, which would keep the address and the time.
	atOnce = 16
)

// Is reports whether r is posted to Path.
func Is(r *http.Request) bool { return r.Method == http.MethodPost && r.URL.Path == Path }

// Handler wraps the contract's handler, whose errors go to Problem.
func Handler(next http.Handler) http.Handler {
	slots := make(chan struct{}, atOnce)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			api.WriteProblem(w, api.StatusProblem(http.StatusUnprocessableEntity), "a ballot carries no cookie and no Authorization header")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "5")
			limits.WriteRefusal(w, r, http.StatusServiceUnavailable, "server busy")
			return
		}
		ctx, cancel := context.WithTimeout(untraced(r.Context()), timeout)
		defer cancel()
		r = r.WithContext(ctx)
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// untraced makes every span below ctx, those of the database's queries
// among them, a child of one that is not sampled, so none is exported
// (rho-kit's sampler goes by the parent).
func untraced(ctx context.Context) context.Context {
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1},
	}))
}

// Problem answers an error as answer does for a refusal and logs only that
// a ballot failed for a fault of the server's own: no path, address, time
// of the ballot or cause that could hold a part of it.
func Problem(
	logger *slog.Logger, status func(error) (int, bool), answer func(http.ResponseWriter, error, int),
) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, _ *http.Request, err error) {
		if code, ok := status(err); ok {
			answer(w, err, code)
			return
		}
		if !errors.Is(err, context.Canceled) {
			logger.LogAttrs(context.Background(), slog.LevelError, "an anonymous ballot could not be stored; its device sends it again")
		}
		api.WriteProblem(w, api.ProblemInternal, "")
	}
}

// Outer takes the ballots out of the stack: as its outermost middleware it
// hands them to the handler Serve names and everything else on.
type Outer struct{ handler atomic.Pointer[http.Handler] }

// Serve names the api's handler, once it is built.
func (o *Outer) Serve(h http.Handler) http.Handler {
	o.handler.Store(&h)
	return h
}

// Middleware is the outermost layer of the stack.
func (o *Outer) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := o.handler.Load(); h != nil && Is(r) {
			(*h).ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
