// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/redis"
)

func newPresence(t *testing.T) *redis.Presence {
	t.Helper()
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("ping (is `make test-services-up` running?): %v", err)
	}
	return redis.NewPresence(client, "test:"+rand.Text()+":")
}

func TestConnectionsCountUntilTheyEndOrAreSwept(t *testing.T) {
	p := newPresence(t)
	ctx := t.Context()
	now := time.Now()
	ada := uuid.NewV7()
	tab1, tab2 := presence.Connection{UserID: ada, ID: "1"}, presence.Connection{UserID: ada, ID: "2"}

	if first, err := p.Connect(ctx, tab1, now, now.Add(time.Minute)); err != nil || !first {
		t.Fatalf("first connect = %v, %v", first, err)
	}
	if first, _ := p.Connect(ctx, tab2, now, now.Add(time.Second)); first {
		t.Error("the second tab counted as first")
	}
	if last, _ := p.Disconnect(ctx, tab1, now); last {
		t.Error("closing one of two tabs counted as last")
	}
	live, err := p.Liveness(ctx, []uuid.UUID{ada, uuid.NewV7()}, now)
	if err != nil || !live[ada].Connected || len(live) != 2 {
		t.Fatalf("liveness %v, %v", live, err)
	}

	// tab2 is not renewed: a sweep after its end reports ada offline, once.
	later := now.Add(2 * time.Second)
	offline, _, err := p.Sweep(ctx, later)
	if err != nil || !slices.Equal(offline, []uuid.UUID{ada}) {
		t.Fatalf("sweep = %v, %v", offline, err)
	}
	if offline, _, _ := p.Sweep(ctx, later); len(offline) != 0 {
		t.Errorf("a second sweep reported %v again", offline)
	}

	if err := p.Renew(ctx, []presence.Connection{tab1}, later.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if live, _ := p.Liveness(ctx, []uuid.UUID{ada}, later); !live[ada].Connected {
		t.Error("a renewed connection does not count")
	}
}

func TestActivityEndsAndTheIntervalAllowsOnce(t *testing.T) {
	p := newPresence(t)
	ctx := t.Context()
	now := time.Now()
	bob := uuid.NewV7()

	if wasIdle, err := p.Touch(ctx, bob, now, now.Add(time.Second)); err != nil || !wasIdle {
		t.Fatalf("first touch = %v, %v", wasIdle, err)
	}
	if wasIdle, _ := p.Touch(ctx, bob, now, now.Add(time.Second)); wasIdle {
		t.Error("a second touch counted as coming back")
	}
	if live, _ := p.Liveness(ctx, []uuid.UUID{bob}, now); !live[bob].Active || live[bob].Connected {
		t.Errorf("liveness %+v", live[bob])
	}
	if err := p.Attend(ctx, bob, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if live, _ := p.Liveness(ctx, []uuid.UUID{bob}, now); !live[bob].Attending {
		t.Errorf("attending liveness %+v", live[bob])
	}
	if live, _ := p.Liveness(ctx, []uuid.UUID{bob}, now.Add(time.Minute)); live[bob].Attending {
		t.Error("attending past its end")
	}
	if err := p.Attend(ctx, bob, now, now); err != nil {
		t.Fatal(err)
	}
	if live, _ := p.Liveness(ctx, []uuid.UUID{bob}, now); live[bob].Attending {
		t.Error("attending after it was ended")
	}
	_, idle, err := p.Sweep(ctx, now.Add(2*time.Second))
	if err != nil || !slices.Equal(idle, []uuid.UUID{bob}) {
		t.Errorf("idle = %v, %v", idle, err)
	}

	for i, want := range []bool{true, false} {
		if ok, err := p.Allow(ctx, "typing:x", time.Minute); err != nil || ok != want {
			t.Errorf("allow %d = %v, %v; want %v", i, ok, err, want)
		}
	}
}

// failingZCount fails the first count of connections, as a Redis that
// stumbles in the middle of a sweep would.
type failingZCount struct {
	goredis.Cmdable
	failed bool
}

func (f *failingZCount) ZCount(ctx context.Context, key, lowest, highest string) *goredis.IntCmd {
	if f.failed {
		return f.Cmdable.ZCount(ctx, key, lowest, highest)
	}
	f.failed = true
	cmd := goredis.NewIntCmd(ctx)
	cmd.SetErr(errors.New("connection reset"))
	return cmd
}

func TestASweepThatFailsPutsItsConnectionsBack(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")})
	t.Cleanup(func() { _ = client.Close() })
	prefix := "test:" + rand.Text() + ":"
	ctx, now, ada := t.Context(), time.Now(), uuid.NewV7()
	if _, err := redis.NewPresence(client, prefix).Connect(ctx, presence.Connection{UserID: ada, ID: "1"}, now, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	later := now.Add(2 * time.Second)
	if _, _, err := redis.NewPresence(&failingZCount{Cmdable: client}, prefix).Sweep(ctx, later); err == nil {
		t.Fatal("the sweep did not fail")
	}
	offline, _, err := redis.NewPresence(client, prefix).Sweep(ctx, later)
	if err != nil || !slices.Equal(offline, []uuid.UUID{ada}) {
		t.Errorf("the next sweep = %v, %v; want ada offline", offline, err)
	}
}
