// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"strconv"
	"sync"
)

// retryKey is the key a tool call's caller gave, from which each keyed
// operation of the call gets its own Idempotency-Key.
type retryKey struct {
	key  string
	mu   sync.Mutex
	seen map[string]int
}

type retryKeyKey struct{}

// WithIdempotencyKey has the operations of a tool call that take an
// Idempotency-Key (the contract's rule, ADR 0033) send one derived from
// key; "" sends none.
func WithIdempotencyKey(ctx context.Context, key string) context.Context {
	if key == "" {
		return ctx
	}
	return context.WithValue(ctx, retryKeyKey{}, &retryKey{key: key, seen: map[string]int{}})
}

// idempotencyKey is the key of the call's next request to operation: the
// caller's key with the operation, and its count after the first, so a
// retry of the whole call sends each of its requests the key it sent the
// first time, and two different requests of one call never share one.
func idempotencyKey(ctx context.Context, operation string) string {
	k, ok := ctx.Value(retryKeyKey{}).(*retryKey)
	if !ok {
		return ""
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.seen[operation]++
	key := k.key + "/" + operation
	if n := k.seen[operation]; n > 1 {
		key += "/" + strconv.Itoa(n)
	}
	return key
}
