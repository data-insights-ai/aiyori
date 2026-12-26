// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package deliverytest has in-memory fakes of the delivery module's
// ports, for the tests of the service and of its adapters.
package deliverytest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

type data struct {
	choices map[uuid.UUID]delivery.Choice
	subs    map[uuid.UUID]delivery.Subscription
	pushed  map[[2]uuid.UUID]time.Time
	events  []notify.Event
	alerts  map[[2]uuid.UUID]alert
	// withdrawn are the withdrawals each subscription got.
	withdrawn map[uuid.UUID]withdrawals
	// restarts counts RestartMissed, which writes once a round.
	restarts int
}

func (d data) clone() data {
	return data{choices: maps.Clone(d.choices), subs: maps.Clone(d.subs), pushed: maps.Clone(d.pushed), events: slices.Clone(d.events), restarts: d.restarts,
		alerts: maps.Clone(d.alerts), withdrawn: maps.Clone(d.withdrawn)}
}

// Store is an in-memory delivery.Store. InTx works on a copy and keeps it
// only when fn succeeds, like a transaction; events count once it commits.
type Store struct {
	mu   *sync.Mutex
	data *data
	inTx bool
}

var _ delivery.Store = (*Store)(nil)

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, data: &data{
		choices: map[uuid.UUID]delivery.Choice{}, subs: map[uuid.UUID]delivery.Subscription{}, pushed: map[[2]uuid.UUID]time.Time{},
		alerts: map[[2]uuid.UUID]alert{}, withdrawn: map[uuid.UUID]withdrawals{},
	}}
}

// lock holds the store, except inside InTx, which holds it already.
func (s *Store) lock() func() {
	if s.inTx {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements delivery.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, delivery.Store) error) error {
	defer s.lock()()
	copied := s.data.clone()
	if err := fn(ctx, &Store{mu: s.mu, data: &copied, inTx: true}); err != nil {
		return err
	}
	*s.data = copied
	return nil
}

// Emit implements delivery.Store.
func (s *Store) Emit(_ context.Context, e notify.Event) error {
	if !s.inTx {
		return errors.New("deliverytest: Emit outside InTx")
	}
	s.data.events = append(s.data.events, e)
	return nil
}

// Events returns the committed events and forgets them.
func (s *Store) Events() []notify.Event {
	defer s.lock()()
	out := s.data.events
	s.data.events = nil
	return out
}

// ChoiceOf implements delivery.Store.
func (s *Store) ChoiceOf(_ context.Context, userID uuid.UUID) (delivery.Choice, error) {
	defer s.lock()()
	return s.choice(userID), nil
}

func (s *Store) choice(userID uuid.UUID) delivery.Choice {
	if c, ok := s.data.choices[userID]; ok {
		return c
	}
	return delivery.DefaultChoice(userID)
}

// ChoicesOf implements delivery.Store.
func (s *Store) ChoicesOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]delivery.Choice, error) {
	defer s.lock()()
	out := map[uuid.UUID]delivery.Choice{}
	for _, id := range ids {
		if c, ok := s.data.choices[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

// LockChoice implements delivery.Store: in a transaction only, which
// stores the defaults of a person without a choice, as the table's row a
// change needs; one transaction runs at a time.
func (s *Store) LockChoice(_ context.Context, userID uuid.UUID, _ time.Time) (delivery.Choice, error) {
	if !s.inTx {
		return delivery.Choice{}, errors.New("deliverytest: LockChoice outside InTx")
	}
	c := s.choice(userID)
	s.data.choices[userID] = c
	return c, nil
}

// SaveChoice implements delivery.Store: a choice LockChoice stored; the
// end of the missed window stays, which only the claims move.
func (s *Store) SaveChoice(_ context.Context, c delivery.Choice, _ time.Time) error {
	defer s.lock()()
	old, ok := s.data.choices[c.UserID]
	if !ok {
		return nil
	}
	c.MissedUntil = old.MissedUntil
	s.data.choices[c.UserID] = c
	return nil
}

// DigestsOn implements delivery.Store.
func (s *Store) DigestsOn(context.Context) ([]delivery.Choice, error) {
	defer s.lock()()
	var out []delivery.Choice
	for _, c := range s.data.choices {
		if (c.DigestHour >= 0 || c.MissedEvery > 0) && c.AddressHash != nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// ClaimDigest implements delivery.Store.
func (s *Store) ClaimDigest(_ context.Context, userID uuid.UUID, day time.Time) (bool, error) {
	defer s.lock()()
	c, ok := s.data.choices[userID]
	if !ok || !c.SentOn.Before(day) {
		return false, nil
	}
	c.SentOn = day
	s.data.choices[userID] = c
	return true, nil
}

// ReleaseDigest implements delivery.Store.
func (s *Store) ReleaseDigest(_ context.Context, userID uuid.UUID, day, previous time.Time) error {
	defer s.lock()()
	if c, ok := s.data.choices[userID]; ok && c.SentOn.Equal(day) {
		c.SentOn = previous
		s.data.choices[userID] = c
	}
	return nil
}

// ClaimMissed implements delivery.Store.
func (s *Store) ClaimMissed(_ context.Context, userID uuid.UUID, until time.Time) (bool, error) {
	defer s.lock()()
	c, ok := s.data.choices[userID]
	if !ok || !c.MissedUntil.Before(until) {
		return false, nil
	}
	c.MissedUntil = until
	s.data.choices[userID] = c
	return true, nil
}

// RestartMissed implements delivery.Store.
func (s *Store) RestartMissed(_ context.Context, userIDs []uuid.UUID, at time.Time) error {
	defer s.lock()()
	s.data.restarts++
	for _, id := range userIDs {
		if c, ok := s.data.choices[id]; ok && c.MissedUntil.Before(at) {
			c.MissedUntil = at
			s.data.choices[id] = c
		}
	}
	return nil
}

// Restarts is how often RestartMissed ran: once a round at most.
func (s *Store) Restarts() int {
	defer s.lock()()
	return s.data.restarts
}

// ReleaseMissed implements delivery.Store.
func (s *Store) ReleaseMissed(_ context.Context, userID uuid.UUID, until, previous time.Time) error {
	defer s.lock()()
	if c, ok := s.data.choices[userID]; ok && c.MissedUntil.Equal(until) {
		c.MissedUntil = previous
		s.data.choices[userID] = c
	}
	return nil
}

// SavePushSubscription implements delivery.Store.
func (s *Store) SavePushSubscription(_ context.Context, sub delivery.Subscription, keep int) (delivery.Subscription, error) {
	defer s.lock()()
	sub.RenewedAt = sub.CreatedAt
	for id, old := range s.data.subs {
		if old.Endpoint == sub.Endpoint && old.UserID != sub.UserID {
			return delivery.Subscription{}, delivery.ErrConflict
		}
		if old.Endpoint == sub.Endpoint {
			delete(s.data.subs, id)
			sub.ID, sub.CreatedAt = old.ID, old.CreatedAt
		}
	}
	s.data.subs[sub.ID] = sub
	mine := s.subsOf(sub.UserID)
	for _, old := range mine[min(keep, len(mine)):] {
		delete(s.data.subs, old.ID)
	}
	return sub, nil
}

func (s *Store) subsOf(userID uuid.UUID) []delivery.Subscription {
	var out []delivery.Subscription
	for _, sub := range s.data.subs {
		if sub.UserID == userID {
			out = append(out, sub)
		}
	}
	slices.SortFunc(out, func(a, b delivery.Subscription) int {
		if c := b.RenewedAt.Compare(a.RenewedAt); c != 0 {
			return c
		}
		return b.ID.Compare(a.ID)
	})
	return out
}

// PushSubscriptionsOf implements delivery.Store.
func (s *Store) PushSubscriptionsOf(_ context.Context, userID uuid.UUID) ([]delivery.Subscription, error) {
	defer s.lock()()
	return s.subsOf(userID), nil
}

// DeletePushSubscription implements delivery.Store.
func (s *Store) DeletePushSubscription(_ context.Context, userID, id uuid.UUID) error {
	defer s.lock()()
	if sub, ok := s.data.subs[id]; !ok || sub.UserID != userID {
		return delivery.ErrNotFound
	}
	delete(s.data.subs, id)
	return nil
}

// DeletePushEndpoint implements delivery.Store.
func (s *Store) DeletePushEndpoint(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data.subs, id)
	return nil
}

// PrunePushSubscriptions implements delivery.Store.
func (s *Store) PrunePushSubscriptions(_ context.Context, renewedBefore time.Time, limit int) (int, error) {
	defer s.lock()()
	n := 0
	for id, sub := range s.data.subs {
		if n < limit && sub.RenewedAt.Before(renewedBefore) {
			delete(s.data.subs, id)
			n++
		}
	}
	return n, nil
}

// ClaimPush implements delivery.Store.
func (s *Store) ClaimPush(_ context.Context, userID, about uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{userID, about}
	if _, ok := s.data.pushed[key]; ok {
		return false, nil
	}
	s.data.pushed[key] = at
	return true, nil
}

// ReleasePush implements delivery.Store.
func (s *Store) ReleasePush(_ context.Context, userID, about uuid.UUID) error {
	defer s.lock()()
	delete(s.data.pushed, [2]uuid.UUID{userID, about})
	return nil
}

// PrunePushed implements delivery.Store.
func (s *Store) PrunePushed(_ context.Context, before time.Time, limit int) (int, error) {
	defer s.lock()()
	n := 0
	maps.DeleteFunc(s.data.pushed, func(_ [2]uuid.UUID, at time.Time) bool {
		gone := n < limit && at.Before(before)
		if gone {
			n++
		}
		return gone
	})
	return n, nil
}

// Pushed counts the pushes recorded as sent to the person.
func (s *Store) Pushed(userID uuid.UUID) int {
	defer s.lock()()
	n := 0
	for key := range s.data.pushed {
		if key[0] == userID {
			n++
		}
	}
	return n
}

// EraseUser implements delivery.Store.
func (s *Store) EraseUser(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.choices, userID)
	maps.DeleteFunc(s.data.subs, func(_ uuid.UUID, sub delivery.Subscription) bool { return sub.UserID == userID })
	maps.DeleteFunc(s.data.pushed, func(key [2]uuid.UUID, _ time.Time) bool { return key[0] == userID })
	maps.DeleteFunc(s.data.alerts, func(key [2]uuid.UUID, _ alert) bool { return key[0] == userID })
	return nil
}

// Open reports whether a transaction is open, for a test that checks
// nothing slow happens inside one.
func (s *Store) Open() bool {
	if s.mu.TryLock() {
		s.mu.Unlock()
		return false
	}
	return true
}
