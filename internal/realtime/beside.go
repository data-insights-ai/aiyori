// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"log/slog"
	"runtime/debug"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"
)

// The node's observers and notifications must not wait on a store, so
// what they ask of chat and Redis runs beside them (beside). It is
// bounded, in all and per person or conversation, so a reconnect storm
// queues instead of multiplying the stores' load; what finds no slot
// within presenceTimeout is dropped and logged, and repaired later: a
// connect the presence missed is told again at the next renewal
// (liveConnections.miss), a disconnect by the sweep, a head trim by the
// token refresh. A panic is logged instead of ending the api.
const (
	besideSlots  = 64
	besidePerKey = 2
)

func newBesideSlots() *concurrency.KeyedSlots[string] {
	return concurrency.NewKeyedSlots[string](besideSlots, besidePerKey)
}

// beside runs fn in a goroutine of its own once a slot of key is free,
// with presenceTimeout for the wait and the work together; dropped, when
// not nil, runs when fn did not run or panicked.
func (rt *Server) beside(what, key string, fn func(ctx context.Context), dropped func()) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), presenceTimeout)
		defer cancel()
		if !rt.besideNow(ctx, what, key, fn) && dropped != nil {
			dropped()
		}
	}()
}

// besideNow is beside's work in the caller's goroutine, until ctx ends;
// ran is false when fn did not run or panicked.
func (rt *Server) besideNow(ctx context.Context, what, key string, fn func(ctx context.Context)) (ran bool) {
	defer func() {
		if p := recover(); p != nil {
			ran = false
			rt.logger.LogAttrs(ctx, slog.LevelError, "realtime: "+what+" panicked",
				slog.Any("panic", p), slog.String("stack", string(debug.Stack())))
		}
	}()
	release, err := rt.besides.Acquire(ctx, key)
	if err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelWarn, "realtime: "+what+" found no slot", slog.Any("error", err))
		return false
	}
	defer release()
	fn(ctx)
	return true
}
