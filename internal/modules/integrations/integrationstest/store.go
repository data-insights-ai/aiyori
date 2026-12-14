// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package integrationstest has in-memory fakes of the integrations
// module's ports, for the tests of the service and of its HTTP adapter.
package integrationstest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/notify"

	"github.com/data-insights-ai/aiyori/internal/egress"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"
)

type data struct {
	integrations map[uuid.UUID]integrations.Integration
	deliveries   map[uuid.UUID]integrations.Delivery
	events       []integrations.Event
	notified     []notify.Message
	failPause    map[uuid.UUID]error // FailPause
}

func (d data) clone() data {
	return data{maps.Clone(d.integrations), maps.Clone(d.deliveries), slices.Clone(d.events), slices.Clone(d.notified), d.failPause}
}

// FailPause fails every pause of webhook id with err, as a database that
// cannot write it.
func (s *Store) FailPause(id uuid.UUID, err error) {
	defer s.lock()()
	if s.d.failPause == nil {
		s.d.failPause = map[uuid.UUID]error{}
	}
	s.d.failPause[id] = err
}

// Store is an in-memory integrations.Store. InTx works on a copy and
// keeps it only when fn succeeds, like a transaction.
type Store struct {
	mu   *sync.Mutex
	d    *data
	inTx bool
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, d: &data{
		integrations: map[uuid.UUID]integrations.Integration{},
		deliveries:   map[uuid.UUID]integrations.Delivery{},
	}}
}

var _ integrations.Store = (*Store)(nil)

// Events returns the events committed so far.
func (s *Store) Events() []integrations.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.events)
}

// Notified returns the notification requests committed so far.
func (s *Store) Notified() []notify.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.notified)
}

// Delivery returns one delivery as stored.
func (s *Store) Delivery(id uuid.UUID) integrations.Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.deliveries[id]
}

// AllDeliveries returns every delivery, oldest first.
func (s *Store) AllDeliveries() []integrations.Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.SortedFunc(maps.Values(s.d.deliveries), func(a, b integrations.Delivery) int { return a.ID.Compare(b.ID) })
}

func (s *Store) lock() func() {
	if s.inTx {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements integrations.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, integrations.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := s.d.clone()
	if err := fn(ctx, &Store{mu: s.mu, d: &copied, inTx: true}); err != nil {
		return err
	}
	*s.d = copied
	return nil
}

// Emit implements integrations.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e integrations.Event) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.d.events = append(s.d.events, e)
	return nil
}

// Notify implements integrations.Store: in a transaction only.
func (s *Store) Notify(_ context.Context, m notify.Message) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.d.notified = append(s.d.notified, m)
	return nil
}

// InsertIntegration implements integrations.Store.
func (s *Store) InsertIntegration(_ context.Context, i integrations.Integration) error {
	defer s.lock()()
	for _, other := range s.d.integrations {
		if i.Kind == integrations.KindCommand && other.Kind == integrations.KindCommand && other.Name == i.Name {
			return integrations.ErrConflict
		}
		if i.Kind == integrations.KindAccount && other.Kind == integrations.KindAccount && other.AccountID == i.AccountID {
			return integrations.ErrConflict
		}
	}
	s.d.integrations[i.ID] = i
	return nil
}

// IntegrationByID implements integrations.Store.
func (s *Store) IntegrationByID(_ context.Context, id uuid.UUID) (integrations.Integration, error) {
	defer s.lock()()
	i, ok := s.d.integrations[id]
	if !ok {
		return integrations.Integration{}, integrations.ErrNotFound
	}
	return i, nil
}

func (s *Store) list(keep func(integrations.Integration) bool, order func(a, b integrations.Integration) int) []integrations.Integration {
	defer s.lock()()
	out := []integrations.Integration{}
	for _, i := range s.d.integrations {
		if keep(i) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, order)
	return out
}

func byID(a, b integrations.Integration) int { return a.ID.Compare(b.ID) }

// IntegrationsOfChannel implements integrations.Store.
func (s *Store) IntegrationsOfChannel(_ context.Context, channelID uuid.UUID) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return i.ChannelID == channelID && i.Kind != integrations.KindCommand
	}, byID), nil
}

// OutgoingOfChannel implements integrations.Store.
func (s *Store) OutgoingOfChannel(_ context.Context, channelID uuid.UUID) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return i.ChannelID == channelID && i.Kind == integrations.KindOutgoing
	}, byID), nil
}

// Commands implements integrations.Store.
func (s *Store) Commands(context.Context) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool { return i.Kind == integrations.KindCommand },
		func(a, b integrations.Integration) int { return cmp.Compare(a.Name, b.Name) }), nil
}

// CommandByName implements integrations.Store.
func (s *Store) CommandByName(ctx context.Context, name string) (integrations.Integration, error) {
	list, _ := s.Commands(ctx)
	for _, i := range list {
		if i.Name == name {
			return i, nil
		}
	}
	return integrations.Integration{}, integrations.ErrNotFound
}

func (s *Store) update(id uuid.UUID, fn func(*integrations.Integration)) error {
	defer s.lock()()
	i, ok := s.d.integrations[id]
	if !ok {
		return integrations.ErrNotFound
	}
	fn(&i)
	s.d.integrations[id] = i
	return nil
}

// UpdateIntegration implements integrations.Store.
func (s *Store) UpdateIntegration(_ context.Context, i integrations.Integration) error {
	return s.update(i.ID, func(stored *integrations.Integration) {
		stored.URL, stored.TriggerWords, stored.Description = i.URL, slices.Clone(i.TriggerWords), i.Description
		stored.ArgumentHint, stored.Visibility, stored.Privileged, stored.Overrides = i.ArgumentHint, i.Visibility, i.Privileged, i.Overrides
		stored.Bearer = slices.Clone(i.Bearer)
	})
}

// UpdateSecret implements integrations.Store.
func (s *Store) UpdateSecret(_ context.Context, id uuid.UUID, tokenHash, salt []byte) error {
	return s.update(id, func(stored *integrations.Integration) { stored.TokenHash, stored.SecretSalt = tokenHash, salt })
}

// PauseWebhook implements integrations.Store.
func (s *Store) PauseWebhook(_ context.Context, id uuid.UUID, at time.Time, notified []uuid.UUID, creator uuid.UUID) (bool, error) {
	defer s.lock()()
	if err := s.d.failPause[id]; err != nil {
		return false, err
	}
	i, ok := s.d.integrations[id]
	if !ok || i.PausedAt != nil || i.CreatedBy != creator || i.Privileged {
		return false, nil
	}
	i.PausedAt, i.PauseNotified = &at, slices.Clone(notified)
	s.d.integrations[id] = i
	return true, nil
}

// ResumeWebhook implements integrations.Store.
func (s *Store) ResumeWebhook(_ context.Context, id uuid.UUID, createdBy uuid.UUID) error {
	return s.update(id, func(stored *integrations.Integration) {
		stored.PausedAt, stored.PauseNotified, stored.CreatedBy = nil, nil, createdBy
	})
}

// DeleteIntegration implements integrations.Store; its deliveries go too.
func (s *Store) DeleteIntegration(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.d.integrations[id]; !ok {
		return integrations.ErrNotFound
	}
	delete(s.d.integrations, id)
	maps.DeleteFunc(s.d.deliveries, func(_ uuid.UUID, d integrations.Delivery) bool { return d.IntegrationID == id })
	return nil
}

// IsIntegrationAccount implements integrations.Store.
func (s *Store) IsIntegrationAccount(_ context.Context, accountID uuid.UUID) (bool, error) {
	return len(s.list(func(i integrations.Integration) bool {
		return i.AccountID == accountID && i.Kind != integrations.KindAccount
	}, byID)) > 0, nil
}

// AccountWebhooks implements integrations.Store.
func (s *Store) AccountWebhooks(context.Context) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool { return i.Kind == integrations.KindAccount }, byID), nil
}

// AccountWebhookOf implements integrations.Store.
func (s *Store) AccountWebhookOf(_ context.Context, accountID uuid.UUID) (integrations.Integration, error) {
	found := s.list(func(i integrations.Integration) bool {
		return i.Kind == integrations.KindAccount && i.AccountID == accountID
	}, byID)
	if len(found) == 0 {
		return integrations.Integration{}, integrations.ErrNotFound
	}
	return found[0], nil
}

// errNoIntegration is the fake's answer to a delivery of no integration,
// which the table's foreign key refuses.
var errNoIntegration = errors.New("integrationstest: no such integration")

// InsertDelivery implements integrations.Store: changed when created; an
// answer's delivery is new, pending and due at its NextAttemptAt.
func (s *Store) InsertDelivery(_ context.Context, d integrations.Delivery) (bool, error) {
	defer s.lock()()
	if _, ok := s.d.integrations[d.IntegrationID]; !ok {
		return false, errNoIntegration
	}
	if d.AnsweredBy != (uuid.UUID{}) {
		d.Attempt = egress.Attempt{Status: egress.DeliveryPending, NextAttemptAt: d.NextAttemptAt}
		d.CreatedAt = *d.NextAttemptAt
	}
	d.UpdatedAt = d.CreatedAt
	for _, other := range s.d.deliveries {
		if d.MessageID != (uuid.UUID{}) && other.IntegrationID == d.IntegrationID && other.MessageID == d.MessageID && other.AnsweredBy == d.AnsweredBy {
			return false, nil
		}
	}
	s.d.deliveries[d.ID] = d
	return true, nil
}

// ClaimDue implements integrations.Store.
func (s *Store) ClaimDue(_ context.Context, now, leaseUntil time.Time, limit int, busy []uuid.UUID) ([]integrations.Delivery, error) {
	defer s.lock()()
	var due []integrations.Delivery
	for _, d := range s.d.deliveries {
		if d.Status == egress.DeliveryPending && !d.NextAttemptAt.After(now) && !slices.Contains(busy, d.IntegrationID) {
			due = append(due, d)
		}
	}
	slices.SortFunc(due, func(a, b integrations.Delivery) int { return a.NextAttemptAt.Compare(*b.NextAttemptAt) })
	due = due[:min(limit, len(due))]
	for n := range due {
		due[n].NextAttemptAt = &leaseUntil
		due[n].Attempts++
		s.d.deliveries[due[n].ID] = due[n]
	}
	return due, nil
}

// FinishDelivery implements integrations.Store: an outcome changes the
// status, the answer, the next attempt and the time of the change.
func (s *Store) FinishDelivery(_ context.Context, d integrations.Delivery, lease time.Time) error {
	defer s.lock()()
	cur, ok := s.d.deliveries[d.ID]
	switch {
	case !ok:
		return nil
	case cur.Status != egress.DeliveryPending || !cur.NextAttemptAt.Equal(lease):
		return batchworker.ErrLeaseLost
	}
	cur.Attempt, cur.UpdatedAt = d.Attempt, d.UpdatedAt
	s.d.deliveries[d.ID] = cur
	return nil
}

// Deliveries implements integrations.Store.
func (s *Store) Deliveries(_ context.Context, integrationID, before uuid.UUID, limit int) ([]integrations.Delivery, error) {
	defer s.lock()()
	out := []integrations.Delivery{}
	for _, d := range s.d.deliveries {
		if d.IntegrationID == integrationID && d.ID.Compare(before) < 0 {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b integrations.Delivery) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// DeleteDeliveriesBefore implements integrations.Store.
func (s *Store) DeleteDeliveriesBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	n := len(s.d.deliveries)
	maps.DeleteFunc(s.d.deliveries, func(_ uuid.UUID, d integrations.Delivery) bool {
		return d.CreatedAt.Before(t) && d.Status != egress.DeliveryPending
	})
	return int64(n - len(s.d.deliveries)), nil
}

// WebhooksCreatedBy implements integrations.Store.
func (s *Store) WebhooksCreatedBy(_ context.Context, creatorID uuid.UUID) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return i.CreatedBy == creatorID && i.Kind != integrations.KindCommand
	}, byID), nil
}

// WorkingWebhooks implements integrations.Store.
func (s *Store) WorkingWebhooks(context.Context) ([]integrations.Integration, error) {
	return s.list(func(i integrations.Integration) bool {
		return (i.Kind == integrations.KindIncoming || i.Kind == integrations.KindOutgoing) && i.PausedAt == nil && !i.Privileged
	}, byID), nil
}

// PendingDeliveries implements integrations.Store.
func (s *Store) PendingDeliveries(_ context.Context, integrationID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for _, d := range s.d.deliveries {
		if d.IntegrationID == integrationID && d.Status == egress.DeliveryPending {
			n++
		}
	}
	return n, nil
}
