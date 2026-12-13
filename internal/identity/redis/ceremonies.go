// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package redis keeps the identity module's passkey ceremonies in Redis:
// short-lived, read once, and safe to lose (the person starts again).
package redis

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

const prefix = "identity:ceremony:"

// Ceremonies implements identity.Ceremonies.
type Ceremonies struct {
	client goredis.Cmdable
}

// NewCeremonies returns a store on client.
func NewCeremonies(client goredis.Cmdable) *Ceremonies { return &Ceremonies{client: client} }

// Save implements identity.Ceremonies. The id is random and unguessable:
// it is the only thing that binds the browser's answer to its challenge.
func (c *Ceremonies) Save(ctx context.Context, ceremony identity.Ceremony, ttl time.Duration) (string, error) {
	value, err := json.Marshal(ceremony)
	if err != nil {
		return "", fmt.Errorf("encode ceremony: %w", err)
	}
	id := rand.Text()
	if err := c.client.Set(ctx, prefix+id, value, ttl).Err(); err != nil {
		return "", fmt.Errorf("store ceremony: %w", err)
	}
	return id, nil
}

// Take implements identity.Ceremonies. GETDEL makes a ceremony usable once,
// so a captured answer cannot be replayed.
func (c *Ceremonies) Take(ctx context.Context, id string) (identity.Ceremony, error) {
	value, err := c.client.GetDel(ctx, prefix+id).Bytes()
	if errors.Is(err, goredis.Nil) {
		return identity.Ceremony{}, identity.ErrCeremonyFailed
	}
	if err != nil {
		return identity.Ceremony{}, fmt.Errorf("take ceremony: %w", err)
	}
	var ceremony identity.Ceremony
	if err := json.Unmarshal(value, &ceremony); err != nil {
		return identity.Ceremony{}, fmt.Errorf("decode ceremony: %w", err)
	}
	return ceremony, nil
}
