// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Budget is an identity.Limiter that allows limit calls per key until it
// is reset, as a window would.
type Budget struct {
	mu    sync.Mutex
	limit int
	used  map[string]int
}

// NewBudget allows limit calls per key.
func NewBudget(limit int) *Budget { return &Budget{limit: limit, used: map[string]int{}} }

// Allow implements identity.Limiter.
func (b *Budget) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used[key] >= b.limit {
		return false, time.Minute, nil
	}
	b.used[key]++
	return true, 0, nil
}

// Reset forgets the calls, as a new window does.
func (b *Budget) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.used)
}

// Spent counts the calls allowed, over every key.
func (b *Budget) Spent() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, used := range b.used {
		n += used
	}
	return n
}

// From is a request from the client address ip, as the api's middleware
// records it for the audit log and the limits.
func From(ip string) context.Context {
	return audit.WithRequest(context.Background(), audit.Request{IP: ip})
}
