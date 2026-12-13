// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"uuid"
)

// statesBatch is how many people one flush reads and sends; the rest wait
// for the next, so a flood of reconnects costs a bounded flush.
const statesBatch = 1000

// changed are the people whose state changed on this replica since the
// last flush: a connection it accepted or ended, activity it was told
// of, a sweep that found someone gone, or a status, do not disturb or
// appearance that changed. Several changes of one person in a second are
// one entry.
type changed struct {
	mu      sync.Mutex
	due     map[uuid.UUID]uint64 // by when it arrived
	arrived uint64
}

func (c *changed) add(ids ...uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.due == nil {
		c.due = map[uuid.UUID]uint64{}
	}
	for _, id := range ids {
		if _, ok := c.due[id]; !ok {
			c.arrived++
			c.due[id] = c.arrived
		}
	}
}

// take removes and returns up to limit people, those who waited longest
// first, so under a flood nobody waits behind later arrivals.
func (c *changed) take(limit int) []uuid.UUID {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.SortedFunc(maps.Keys(c.due), func(a, b uuid.UUID) int { return cmp.Compare(c.due[a], c.due[b]) })
	out = out[:min(len(out), limit)]
	for _, id := range out {
		delete(c.due, id)
	}
	return out
}

// Changed queues the states of ids for the next flush: internal/app calls
// it for the status and do not disturb changes the outbox relays.
func (s *Service) Changed(ids ...uuid.UUID) { s.changed.add(ids...) }

// FlushStates reads the states of the people whose state changed, at most
// statesBatch, and broadcasts them; internal/app calls it once a second.
// What fails waits for the next call.
func (s *Service) FlushStates(ctx context.Context) error {
	if s.broadcaster == nil {
		return nil
	}
	ids := s.changed.take(statesBatch)
	if len(ids) == 0 {
		return nil
	}
	states, err := s.States(ctx, ids)
	if err == nil {
		err = s.broadcaster.Broadcast(ctx, states)
	}
	if err != nil {
		s.changed.add(ids...)
	}
	return err
}
