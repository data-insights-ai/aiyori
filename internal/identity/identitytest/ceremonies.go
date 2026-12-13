// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Ceremonies is an in-memory identity.Ceremonies. Expire forgets every
// saved ceremony, as the real store does after its lifetime.
type Ceremonies struct {
	mu    sync.Mutex
	next  int
	saved map[string]identity.Ceremony
}

// NewCeremonies returns an empty store.
func NewCeremonies() *Ceremonies { return &Ceremonies{saved: map[string]identity.Ceremony{}} }

// Save implements identity.Ceremonies.
func (c *Ceremonies) Save(_ context.Context, ceremony identity.Ceremony, _ time.Duration) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	id := "ceremony-" + strconv.Itoa(c.next)
	c.saved[id] = ceremony
	return id, nil
}

// Take implements identity.Ceremonies.
func (c *Ceremonies) Take(_ context.Context, id string) (identity.Ceremony, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ceremony, ok := c.saved[id]
	if !ok {
		return identity.Ceremony{}, identity.ErrCeremonyFailed
	}
	delete(c.saved, id)
	return ceremony, nil
}

// Expire forgets every saved ceremony.
func (c *Ceremonies) Expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.saved)
}

// Len is the number of ceremonies kept.
func (c *Ceremonies) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.saved)
}
