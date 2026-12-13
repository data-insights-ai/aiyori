// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"
)

// Turns bounds a round of calls to outside receivers that take turns by a
// key (a webhook, a channel): Lanes calls at once, Batch claims in all,
// each leased for Lease.
type Turns struct {
	Lanes, Batch int
	Lease        time.Duration
	Now          func() time.Time
}

// InTurns is one round: Lanes lanes drain due items (rho-kit's
// batchworker.DrainLeased) and claim never skips a key but those in
// flight now, which it gets as busy; a key is free again once its
// attempt is finished, so a lane that is done takes the next due item,
// of any key nobody is calling. One slow or flooded receiver therefore
// holds one lane, and the others go on. A lane that finds nothing it may
// take ends; the round ends after Batch claims or when every lane has,
// and returns how many it claimed, so the caller runs another while it
// claims any.
//
// This belongs beside DrainLeased in rho-kit's batchworker and moves there
// with https://github.com/bds421/rho-kit/issues/172.
func InTurns[T, R any](
	ctx context.Context, t Turns, key func(T) uuid.UUID,
	claim func(ctx context.Context, now, until time.Time, busy []uuid.UUID) (T, bool, error),
	attempt func(context.Context, T) R,
	finish func(context.Context, T, R, time.Time) error,
) (int, error) {
	var (
		mu    sync.Mutex
		busy  = map[uuid.UUID]bool{}
		n     int
		errs  []error
		lanes sync.WaitGroup
	)
	// Under mu, so no two lanes take the same key.
	take := func(ctx context.Context, now, until time.Time) (T, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		var none T
		if n >= t.Batch {
			return none, false, nil
		}
		item, ok, err := claim(ctx, now, until, slices.Collect(maps.Keys(busy)))
		if err != nil || !ok {
			return none, false, err
		}
		n++
		busy[key(item)] = true
		return item, true, nil
	}
	done := func(ctx context.Context, item T, r R, until time.Time) error {
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			delete(busy, key(item))
		}()
		return finish(ctx, item, r, until)
	}
	for range t.Lanes {
		lanes.Go(func() {
			_, err := batchworker.DrainLeased(ctx, batchworker.Lease{Duration: t.Lease, Now: t.Now}, take, attempt, done)
			mu.Lock()
			defer mu.Unlock()
			errs = append(errs, err)
		})
	}
	lanes.Wait()
	return n, errors.Join(errs...)
}
