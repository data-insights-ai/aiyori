// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package redis keeps the assistants' spend per key and month in Redis
// (billing.Spend), so a call is checked against its limits without
// summing the runs, and the work role's announcement of its fallback key
// (billing.Announced). The runs in PostgreSQL stay the record: a spend that
// is missing, or older than KeepFor, is summed from them again, so a lost
// Redis or an addition that failed is wrong for KeepFor at most
// (docs/adr/0007-redis-and-postgres.md).
package redis

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
)

// Prefix is where the spend is kept; tests pass their own.
const Prefix = "assistant:spend:"

// KeepFor is how long a spend summed from the runs is kept before it is
// summed again.
const KeepFor = 10 * time.Minute

// add counts to a spend only while it is kept: one that is gone is summed
// from the runs, which hold this cost already.
var add = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return redis.call('INCRBY', KEYS[1], ARGV[1]) end
return false`)

// Spend implements billing.Spend.
type Spend struct {
	client goredis.Cmdable
	prefix string
}

// NewSpend returns spend on client under prefix.
func NewSpend(client goredis.Cmdable, prefix string) *Spend {
	return &Spend{client: client, prefix: prefix}
}

// Spent implements billing.Spend. Of two callers that both miss, the
// first one's sum is kept (SET NX).
func (s *Spend) Spent(ctx context.Context, account string, load func(context.Context) (billing.Micros, error)) (billing.Micros, error) {
	key := s.prefix + account
	raw, err := s.client.Get(ctx, key).Result()
	if err == nil {
		n, err := strconv.ParseInt(raw, 10, 64)
		return billing.Micros(n), err
	}
	if !errors.Is(err, goredis.Nil) {
		return 0, fmt.Errorf("read spend: %w", err)
	}
	sum, err := load(ctx)
	if err != nil {
		return 0, err
	}
	if err := s.client.SetArgs(ctx, key, int64(sum), goredis.SetArgs{Mode: "NX", TTL: KeepFor}).Err(); err != nil && !errors.Is(err, goredis.Nil) {
		return 0, fmt.Errorf("keep spend: %w", err)
	}
	return sum, nil
}

// Add implements billing.Spend.
func (s *Spend) Add(ctx context.Context, account string, cost billing.Micros) error {
	err := add.Run(ctx, s.client, []string{s.prefix + account}, int64(cost)).Err()
	if errors.Is(err, goredis.Nil) {
		return nil
	}
	return err
}

// RunsPrefix leads the keys of the model calls running per person or
// channel (admission.SharedSlots): one sorted set of leases each.
const RunsPrefix = "assistant:runs:"
