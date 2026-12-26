// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package delivery

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// pruneBatch is how many rows one delete of Prune removes at most, so no
// statement holds many rows however many piled up.
const pruneBatch = 1000

// Prune deletes the subscriptions no browser renewed for
// SubscriptionRetention and forgets the pushes that went before a push
// could still wait (PushMaxAge) and the alerts of AlertRetention ago, a
// batch at a time each; it returns how many of each, the alerts with the
// pushes. It checks no caller: compliance's sweep runs it.
func (s *Service) Prune(ctx context.Context) (subscriptions, pushes int, err error) {
	now := s.Now()
	if subscriptions, err = batches(ctx, now.Add(-SubscriptionRetention), s.Store.PrunePushSubscriptions); err != nil {
		return subscriptions, 0, err
	}
	if pushes, err = batches(ctx, now.Add(-PushMaxAge), s.Store.PrunePushed); err != nil {
		return subscriptions, pushes, err
	}
	alerts, err := batches(ctx, now.Add(-AlertRetention), s.Store.PruneAlerts)
	return subscriptions, pushes + alerts, err
}

// batches runs prune until a batch comes back short and returns how many
// it removed in all.
func batches(ctx context.Context, before time.Time, prune func(context.Context, time.Time, int) (int, error)) (int, error) {
	total := 0
	for {
		n, err := prune(ctx, before, pruneBatch)
		total += n
		if err != nil || n < pruneBatch {
			return total, err
		}
	}
}

// Export is a person's choice and their browsers, for their data
// export. It checks no caller; compliance does.
func (s *Service) Export(ctx context.Context, userID uuid.UUID) (notify.DeliveryView, []Subscription, error) {
	c, err := s.Of(ctx, userID)
	if err != nil {
		return notify.DeliveryView{}, nil, err
	}
	subs, err := s.Store.PushSubscriptionsOf(ctx, userID)
	return c, subs, err
}

// Erase deletes a person's choice and subscriptions when their account is
// deleted. It checks no caller.
func (s *Service) Erase(ctx context.Context, userID uuid.UUID) error {
	return s.Store.EraseUser(ctx, userID)
}
