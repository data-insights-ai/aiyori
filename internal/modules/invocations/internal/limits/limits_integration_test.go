// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package limits_test

import (
	"cmp"
	"context"
	"crypto/rand"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	redisrl "github.com/bds421/rho-kit/data/ratelimit/redis/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
)

// workACL is the work login's ACL rule as deploy/compose/secrets.sh writes
// it, without its password.
var workACL = regexp.MustCompile(`(?m)^user work on #\$\(hash \w+\) (.*)$`)

// The caps count under the work login as they do under the api's, in the
// keys rho-kit's WithRedis gives a keyed limiter (ratelimit:keyed:<name>:):
// a wake counted by one work replica counts for the other and for the
// api, and the login reaches no other limiter's keys.
func TestTheCapsCountUnderTheWorkLogin(t *testing.T) {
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
	limiter := func(name string) *redisrl.Limiter {
		c := goredis.NewClient(&goredis.Options{Addr: addr, Username: user, Password: password})
		t.Cleanup(func() { _ = c.Close() })
		return redisrl.New(c, time.Hour, 2, redisrl.WithKeyPrefix("ratelimit:keyed:"+name))
	}
	key := "asker-" + rand.Text()
	for _, name := range []string{limits.PerAskerLimiter, limits.PerChannelLimiter} {
		first, second := limiter(name), limiter(name)
		for i, l := range []*redisrl.Limiter{first, second} {
			ok, _, err := l.Allow(t.Context(), key)
			if !ok || err != nil {
				t.Fatalf("%s, replica %d: %v, %v", name, i, ok, err)
			}
		}
		ok, retry, err := first.Allow(t.Context(), key)
		if ok || retry <= 0 || err != nil {
			t.Errorf("%s past its cap across replicas: %v, %v, %v", name, ok, retry, err)
		}
	}
	_, _, err = limiter("webhooks").Allow(t.Context(), key)
	if err == nil || !strings.Contains(err.Error(), "NOPERM") {
		t.Errorf("another limiter's keys: %v, want NOPERM", err)
	}
}
