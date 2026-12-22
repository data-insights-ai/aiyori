// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// List is one page of the caller's notifications and how many of all of
// theirs are unread, up to 100.
type List struct {
	notify.Page[notify.Notification]
	Unread int
}

// Notifications lists the caller's notifications, newest first, older
// than before (the zero UUID for the newest); unreadOnly leaves read ones
// out.
func (s *Service) Notifications(ctx context.Context, before uuid.UUID, unreadOnly bool, limit int) (List, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return List{}, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = paging.Limit(limit)
	items, err := s.store.Notifications(ctx, me, before, unreadOnly, limit+1)
	if err != nil {
		return List{}, err
	}
	unread, err := s.store.UnreadCount(ctx, me)
	if err != nil {
		return List{}, err
	}
	page := notify.Page[notify.Notification]{Items: items}
	if len(items) > limit {
		page = notify.Page[notify.Notification]{Items: items[:limit], Next: items[limit-1].ID}
	}
	// The cursor follows what is stored; an entry about reactions that no
	// longer counts leaves only a shorter page.
	if page.Items, err = s.withReactions(ctx, me, page.Items); err != nil {
		return List{}, err
	}
	return List{Page: page, Unread: unread}, nil
}

// MarkRead marks one of the caller's notifications read; someone else's
// is notify.ErrNotFound. The caller's other tabs refetch.
func (s *Service) MarkRead(ctx context.Context, id uuid.UUID) error {
	me, err := notify.Caller(ctx)
	if err != nil {
		return err
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.MarkRead(ctx, me, id, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, notify.UserEvent(notify.NotificationsRead, me))
	})
}

// MarkAllRead marks the caller's unread notifications read, all of them
// or those of one conversation or thread but its reactions (notify.Filter).
func (s *Service) MarkAllRead(ctx context.Context, f notify.Filter) error {
	me, err := notify.Caller(ctx)
	if err != nil {
		return err
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		n, err := tx.MarkAllRead(ctx, me, f, s.kernel.Now())
		if err != nil || n == 0 {
			return err
		}
		return tx.Emit(ctx, notify.UserEvent(notify.NotificationsRead, me))
	})
}

// Retention is how long notifications are kept: read ones for Read, all
// for All (docs/explanation/notifications.md).
type Retention struct{ Read, All time.Duration }

// Prune deletes the notifications that outlived r and returns how many.
// It deletes a batch at a time until one comes back short, so no
// statement holds many rows however much has piled up. It needs no
// caller: the api runs it on its own.
func (s *Service) Prune(ctx context.Context, r Retention) (int, error) {
	now := s.kernel.Now()
	total := 0
	for {
		n, err := s.store.Prune(ctx, now.Add(-r.Read), now.Add(-r.All), s.kernel.PruneBatch())
		total += n
		if err != nil || n < s.kernel.PruneBatch() {
			return total, err
		}
	}
}
