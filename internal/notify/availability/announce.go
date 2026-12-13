// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package availability

import (
	"context"
	"time"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// AnnounceAvailability tells the watchers of each person (availability.changed)
// whose do not disturb turned on or off between since and now, as their
// notification hours started or ended or their own pause ran out, so no
// screen shows a stale mark. Nobody else knows when that happens: the api
// calls it every interval with what the previous call returned, and the
// first time with the interval before now. A change made by hand is told
// at once (change).
func (s *Service) AnnounceAvailability(ctx context.Context, since time.Time) (time.Time, error) {
	now := s.kernel.Now()
	candidates, err := s.store.SettingsChangingBetween(ctx, since, now)
	if err != nil || len(candidates) == 0 {
		return now, err
	}
	err = notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		for _, st := range candidates {
			if st.Status(since).Active == st.Status(now).Active {
				continue
			}
			if err := tx.Emit(ctx, notify.AvailabilityEvent(st.UserID)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return since, err
	}
	return now, nil
}
