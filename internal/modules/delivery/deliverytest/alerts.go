// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// alert is one conversation's last alert, by person and conversation.
type alert struct {
	delivery.Alert
	shown, read time.Time
}

// withdrawals are the pushes that show nothing a browser got.
type withdrawals struct {
	last  time.Time
	count int
}

// ShowAlert implements delivery.AlertStore.
func (s *Store) ShowAlert(_ context.Context, a delivery.Alert, at time.Time) error {
	defer s.lock()()
	s.data.alerts[[2]uuid.UUID{a.UserID, a.ChannelID}] = alert{Alert: a, shown: at}
	return nil
}

// covered is the unread alert seen covers, if there is one.
func (s *Store) covered(seen notify.Seen) (key [2]uuid.UUID, a alert, ok bool) {
	key = [2]uuid.UUID{seen.UserID, seen.ChannelID}
	a, ok = s.data.alerts[key]
	return key, a, ok && a.read.IsZero() && a.ThreadRootID == seen.ThreadRootID && a.MessageID.Compare(seen.UpTo) <= 0
}

// HasAlert implements delivery.AlertStore.
func (s *Store) HasAlert(_ context.Context, seen notify.Seen) (bool, error) {
	defer s.lock()()
	_, _, ok := s.covered(seen)
	return ok, nil
}

// ReadAlert implements delivery.AlertStore.
func (s *Store) ReadAlert(_ context.Context, seen notify.Seen, at time.Time) (bool, error) {
	defer s.lock()()
	key, a, ok := s.covered(seen)
	if !ok {
		return false, nil
	}
	a.read = at
	s.data.alerts[key] = a
	return true, nil
}

// AlertsRead implements delivery.AlertStore.
func (s *Store) AlertsRead(_ context.Context, userID uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var read []alert
	for _, a := range s.data.alerts {
		if a.UserID == userID && !a.read.IsZero() {
			read = append(read, a)
		}
	}
	slices.SortFunc(read, func(a, b alert) int {
		if c := b.read.Compare(a.read); c != 0 {
			return c
		}
		return b.ID.Compare(a.ID)
	})
	var out []uuid.UUID
	for _, a := range read[:min(limit, len(read))] {
		out = append(out, a.ID)
	}
	return out, nil
}

// ForgetAlerts implements delivery.AlertStore.
func (s *Store) ForgetAlerts(_ context.Context, userID uuid.UUID, ids []uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data.alerts, func(_ [2]uuid.UUID, a alert) bool {
		return a.UserID == userID && slices.Contains(ids, a.ID)
	})
	return nil
}

// ClaimWithdrawal implements delivery.AlertStore.
func (s *Store) ClaimWithdrawal(_ context.Context, subscriptionID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	sub, ok := s.data.subs[subscriptionID]
	if !ok || !sub.Withdraws || !sub.RenewedAt.After(at.Add(-delivery.WithdrawalFresh)) {
		return false, nil
	}
	w := s.data.withdrawn[subscriptionID]
	if !w.last.After(at.Add(-delivery.WithdrawalWindow)) && sub.RenewedAt.After(w.last) {
		w.count = 0
	}
	if w.count >= delivery.WithdrawalsPerWindow {
		return false, nil
	}
	w.count, w.last = w.count+1, at
	s.data.withdrawn[subscriptionID] = w
	return true, nil
}

// PruneAlerts implements delivery.AlertStore.
func (s *Store) PruneAlerts(_ context.Context, before time.Time, limit int) (int, error) {
	defer s.lock()()
	n := 0
	maps.DeleteFunc(s.data.alerts, func(_ [2]uuid.UUID, a alert) bool {
		gone := n < limit && a.shown.Before(before)
		if gone {
			n++
		}
		return gone
	})
	return n, nil
}
