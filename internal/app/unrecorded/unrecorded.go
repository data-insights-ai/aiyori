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
	"bytes"
	"context"
	"errors"
	"io"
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

// maxBody bounds a ballot, about 1.5 KB of JSON.
const maxBody = 8 << 10

// Bounds are what one api replica gives the ballots, in place of a limit
// per address, which would keep the address and the time.
type Bounds struct {
	// Read is how long a sender may take over the body. No slot is held
	// meanwhile: who sends slowly keeps nobody else from voting.
	Read time.Duration
	// AtOnce is how many whole ballots are checked and stored at once,
	// Wait how long another one waits for its turn, and Check how long one
	// may take.
	AtOnce      int
	Wait, Check time.Duration
}

// Default is what the api serves with. AtOnce is a quarter of the
// database's default connections (DATABASE_MAX_CONNS): anyone may send
// ballots, and a flood of them must leave the rest to everyone else.
var Default = Bounds{Read: 5 * time.Second, AtOnce: 8, Wait: 3 * time.Second, Check: 10 * time.Second}

// Is reports whether r is posted to Path.
func Is(r *http.Request) bool { return r.Method == http.MethodPost && r.URL.Path == Path }

// Handler wraps the contract's handler, whose errors go to Problem.
func Handler(logger *slog.Logger, next http.Handler, b Bounds) http.Handler {
	slots := make(chan struct{}, b.AtOnce)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Before net/http does, which logs a panic with the sender's address.
		defer func() {
			if recover() != nil {
				logFault(logger)
				api.WriteProblem(w, api.ProblemInternal, "")
			}
		}()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			api.WriteProblem(w, api.StatusProblem(http.StatusUnprocessableEntity), "a ballot carries no cookie and no Authorization header")
			return
		}
		body, status := whole(w, r, b.Read)
		if status != 0 {
			api.WriteProblem(w, api.StatusProblem(status), "")
			return
		}
		turn := time.NewTimer(b.Wait)
		defer turn.Stop()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		case <-turn.C:
			w.Header().Set("Retry-After", "5")
			limits.WriteRefusal(w, r, http.StatusServiceUnavailable, "server busy")
			return
		}
		ctx, cancel := context.WithTimeout(untraced(r.Context()), b.Check)
		defer cancel()
		r = r.WithContext(ctx)
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// whole reads the body, or answers the status that refuses it: too large,
// or not there within the time.
func whole(w http.ResponseWriter, r *http.Request, within time.Duration) ([]byte, int) {
	conn := http.NewResponseController(w)
	_ = conn.SetReadDeadline(time.Now().Add(within)) // a writer without a connection has none
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		return nil, http.StatusRequestEntityTooLarge
	}
	if err != nil {
		return nil, http.StatusRequestTimeout
	}
	_ = conn.SetReadDeadline(time.Time{})
	return body, 0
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
			logFault(logger)
		}
		api.WriteProblem(w, api.ProblemInternal, "")
	}
}

func logFault(logger *slog.Logger) {
	logger.LogAttrs(context.Background(), slog.LevelError, "an anonymous ballot could not be stored; its device sends it again")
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
