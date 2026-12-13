// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package redis

import (
	"context"
	"errors"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// FallbackKey is where the work role announces its fallback key's
// provider.
const FallbackKey = "assistant:fallback"

// AnnounceEvery is how often the work role announces it; an announcement
// lasts three times as long, so it ends soon after the work role stops.
const AnnounceEvery = time.Minute

// Fallback announces the provider of the configured fallback key from the
// work role, which holds the key, to the api, which does not
// (billing.Announced). Redis may lose it: the next announcement brings it
// back, and while the work role is down no answer runs anyway.
type Fallback struct {
	client goredis.Cmdable
	key    string
}

// NewFallback returns the announcement at key on client.
func NewFallback(client goredis.Cmdable, key string) *Fallback {
	return &Fallback{client: client, key: key}
}

// Announce says provider has a fallback key, for 3 × AnnounceEvery; ""
// says there is none.
func (f *Fallback) Announce(ctx context.Context, provider string) error {
	if provider == "" {
		return f.client.Del(ctx, f.key).Err()
	}
	return f.client.Set(ctx, f.key, provider, 3*AnnounceEvery).Err()
}

// FallbackProvider implements billing.Announced.
func (f *Fallback) FallbackProvider(ctx context.Context) (string, error) {
	provider, err := f.client.Get(ctx, f.key).Result()
	if errors.Is(err, goredis.Nil) {
		return "", nil
	}
	return provider, err
}
