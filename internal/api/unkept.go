// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import (
	"context"
	"sync/atomic"
)

// A handler marks a request's answer Unkept when no retry may get it
// again: the store of Idempotency-Keys would keep it, and the request's
// body fingerprint, beside who asked (internal/app/idempotency). A vote on
// an anonymous poll is one: its body names the choice (docs/explanation/documents-and-polls.md).

type unkeptKey struct{}

// WithUnkept returns ctx with room for a handler to mark the answer
// Unkept; the idempotency middleware's route sets it.
func WithUnkept(ctx context.Context) context.Context {
	return context.WithValue(ctx, unkeptKey{}, new(atomic.Bool))
}

// Unkept marks the answer of the request of ctx as one nothing keeps.
func Unkept(ctx context.Context) {
	if b, ok := ctx.Value(unkeptKey{}).(*atomic.Bool); ok {
		b.Store(true)
	}
}

// IsUnkept reports whether a handler marked the answer Unkept.
func IsUnkept(ctx context.Context) bool {
	b, ok := ctx.Value(unkeptKey{}).(*atomic.Bool)
	return ok && b.Load()
}
