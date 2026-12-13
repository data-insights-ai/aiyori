// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"context"
	"crypto/rand"
	"os"
	"testing"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
)

func newSpend(t *testing.T) *redis.Spend {
	t.Helper()
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("ping (is `make test-services-up` running?): %v", err)
	}
	return redis.NewSpend(client, "test:"+rand.Text()+":")
}

func TestASpendIsSummedOnceAndThenCounted(t *testing.T) {
	s := newSpend(t)
	ctx := t.Context()
	loads := 0
	load := func(context.Context) (billing.Micros, error) { loads++; return 500, nil }
	// Before anything is kept, an addition is left to the next sum.
	if err := s.Add(ctx, "k", 100); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Spent(ctx, "k", load); err != nil || got != 500 {
		t.Fatalf("first read %d, %v", got, err)
	}
	if err := s.Add(ctx, "k", 250); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Spent(ctx, "k", load); got != 750 || loads != 1 {
		t.Errorf("read %d after %d loads, want 750 after 1", got, loads)
	}
	if got, _ := s.Spent(ctx, "other", load); got != 500 || loads != 2 {
		t.Errorf("another account: %d after %d loads", got, loads)
	}
}

func TestTheFallbackIsAnnouncedUntilNoneIs(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	f := redis.NewFallback(client, "test:"+rand.Text()+":fallback")
	ctx := t.Context()
	if got, err := f.FallbackProvider(ctx); got != "" || err != nil {
		t.Fatalf("before an announcement: %q, %v", got, err)
	}
	if err := f.Announce(ctx, "anthropic"); err != nil {
		t.Fatal(err)
	}
	if got, err := f.FallbackProvider(ctx); got != "anthropic" || err != nil {
		t.Errorf("announced: %q, %v", got, err)
	}
	if err := f.Announce(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := f.FallbackProvider(ctx); got != "" || err != nil {
		t.Errorf("after none: %q, %v", got, err)
	}
}
