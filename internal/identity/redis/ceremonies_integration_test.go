// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"errors"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/redis"
)

func TestACeremonyIsTakenOnceAndExpires(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	store := redis.NewCeremonies(client)
	ctx := t.Context()

	id, err := store.Save(ctx, identity.Ceremony{Kind: identity.CeremonyLogin, State: []byte("state")}, time.Minute)
	if err != nil {
		t.Fatalf("save (is `make test-services-up` running?): %v", err)
	}
	got, err := store.Take(ctx, id)
	if err != nil || string(got.State) != "state" || got.Kind != identity.CeremonyLogin {
		t.Fatalf("take = %+v, %v", got, err)
	}
	if _, err := store.Take(ctx, id); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("second take: %v, want ErrCeremonyFailed", err)
	}

	short, err := store.Save(ctx, identity.Ceremony{Kind: identity.CeremonyLogin}, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ttl := client.PTTL(ctx, "identity:ceremony:"+short).Val()
	if ttl > time.Millisecond {
		t.Errorf("ttl %v, want at most 1ms", ttl)
	}
}
