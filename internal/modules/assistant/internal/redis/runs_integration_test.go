// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package redis_test

import (
	"cmp"
	"context"
	"crypto/rand"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/data/lock/redislock/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
)

// workACL is the work login's ACL rule as deploy/compose/secrets.sh writes
// it, without its password.
var workACL = regexp.MustCompile(`(?m)^user work on #\$\(hash \w+\) (.*)$`)

// The model calls' slots run as the work login may: with its ACL a
// person holds AI_MAX_RUNS_PER_PERSON slots across two replicas' clients,
// and a released one is free again.
func TestRunSlotsWorkUnderTheWorkLogin(t *testing.T) {
	addr := cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")
	admin := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = admin.Close() })
	script, err := os.ReadFile("../../../../../deploy/compose/secrets.sh")
	if err != nil {
		t.Fatal(err)
	}
	rule := workACL.FindSubmatch(script)
	if rule == nil {
		t.Fatal("no work login in secrets.sh")
	}
	user, password := "work-"+strings.ToLower(rand.Text()), rand.Text()
	args := []any{"ACL", "SETUSER", user, "on", ">" + password}
	for r := range strings.FieldsSeq(string(rule[1])) {
		args = append(args, r)
	}
	if err := admin.Do(t.Context(), args...).Err(); err != nil {
		t.Fatalf("ACL SETUSER (is `make test-services-up` running?): %v", err)
	}
	t.Cleanup(func() { admin.Do(context.Background(), "ACL", "DELUSER", user) })
	slots := func() *redislock.Slots {
		c := goredis.NewClient(&goredis.Options{Addr: addr, Username: user, Password: password})
		t.Cleanup(func() { _ = c.Close() })
		return redislock.NewSlots(c, 1, redislock.WithSlotsPrefix(redis.RunsPrefix))
	}
	first, second := slots(), slots()
	person := "person-" + rand.Text()
	release, ok, err := first.TryAcquire(t.Context(), person)
	if !ok || err != nil {
		t.Fatalf("first: %v, %v", ok, err)
	}
	if _, ok, err := second.TryAcquire(t.Context(), person); ok || err != nil {
		t.Fatalf("the other replica: %v, %v; want refused", ok, err)
	}
	release()
	again, ok, err := second.TryAcquire(t.Context(), person)
	if !ok || err != nil {
		t.Fatalf("after the release: %v, %v", ok, err)
	}
	again()
}
