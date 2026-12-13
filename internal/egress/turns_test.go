// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// queue is due items by key, claimed in order, skipping busy keys.
type queue struct {
	mu       sync.Mutex
	due      []uuid.UUID // the key of each due item
	inFlight map[uuid.UUID]int
	most     int // the most calls of one key at once
}

func (q *queue) claim(_ context.Context, _, _ time.Time, busy []uuid.UUID) (uuid.UUID, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, k := range q.due {
		if !slices.Contains(busy, k) {
			q.due = slices.Delete(q.due, i, i+1)
			return k, true, nil
		}
	}
	return uuid.UUID{}, false, nil
}

func (q *queue) enter(k uuid.UUID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.inFlight[k]++
	q.most = max(q.most, q.inFlight[k])
}

func (q *queue) leave(k uuid.UUID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.inFlight[k]--
}

// A slow receiver holds one lane: the others work through the rest of the
// due items, the next of a key once its last is finished, and never two
// of one key at once.
func TestASlowReceiverHoldsOneLane(t *testing.T) {
	t.Parallel()
	slow, fast := uuid.NewV7(), uuid.NewV7()
	q := &queue{due: []uuid.UUID{slow, slow, fast, fast, fast, fast}, inFlight: map[uuid.UUID]int{}}
	fastDone, fastLeft := make(chan struct{}), 4
	attempt := func(_ context.Context, k uuid.UUID) uuid.UUID {
		q.enter(k)
		if k == slow {
			<-fastDone // the slow call answers only after every fast one
		}
		return k
	}
	finish := func(_ context.Context, k, _ uuid.UUID, _ time.Time) error {
		q.leave(k)
		if k == fast {
			q.mu.Lock()
			if fastLeft--; fastLeft == 0 {
				close(fastDone)
			}
			q.mu.Unlock()
		}
		return nil
	}
	turns := egress.Turns{Lanes: 3, Batch: 10, Lease: time.Minute}
	n, err := egress.InTurns(t.Context(), turns, func(k uuid.UUID) uuid.UUID { return k }, q.claim, attempt, finish)
	if err != nil || n != 6 || len(q.due) != 0 {
		t.Fatalf("claimed %d, %v; left %d", n, err, len(q.due))
	}
	if q.most != 1 {
		t.Errorf("%d calls of one key at once", q.most)
	}
}

// A round claims at most Batch items.
func TestARoundStopsAtItsBatch(t *testing.T) {
	t.Parallel()
	q := &queue{inFlight: map[uuid.UUID]int{}}
	for range 5 {
		q.due = append(q.due, uuid.NewV7())
	}
	turns := egress.Turns{Lanes: 2, Batch: 3, Lease: time.Minute}
	n, err := egress.InTurns(t.Context(), turns, func(k uuid.UUID) uuid.UUID { return k }, q.claim,
		func(_ context.Context, k uuid.UUID) uuid.UUID { return k },
		func(context.Context, uuid.UUID, uuid.UUID, time.Time) error { return nil })
	if err != nil || n != 3 || len(q.due) != 2 {
		t.Errorf("claimed %d, %v; left %d", n, err, len(q.due))
	}
}
