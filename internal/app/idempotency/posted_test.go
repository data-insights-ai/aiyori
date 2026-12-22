// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
)

// A request learns the key the store keeps it under, so what it starts
// before it posts can be found by its retry.
func TestARequestKnowsItsKey(t *testing.T) {
	ctx := api.WithPosting(t.Context())
	if _, _, ok, err := idempotency.InMemory().TryLock(ctx, "route:caller:build-7", []byte("body"), time.Minute); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if got := api.PostingOf(ctx).Key(); got != "route:caller:build-7" {
		t.Errorf("key %q", got)
	}
	if got := api.PostingOf(t.Context()).Key(); got != "" {
		t.Errorf("a request without a key: %q", got)
	}
}
