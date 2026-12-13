// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scheduledmessagestest has an in-memory fake of the scheduled
// messages module's Store and Harness, the module on the real chat
// service with the drafts and reminders it counts, for its tests.
package scheduledmessagestest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

type data struct {
	scheduled map[uuid.UUID]scheduledmessages.Scheduled
	proposals map[uuid.UUID]scheduledmessages.Proposal
	events    []scheduledmessages.Event
}

func (d data) clone() data {
	return data{scheduled: maps.Clone(d.scheduled), proposals: maps.Clone(d.proposals), events: slices.Clone(d.events)}
}

// Store is an in-memory scheduledmessages.Store (moduletest.Memory):
// events count only when their transaction commits.
type Store struct {
	m   *moduletest.Memory[data]
	now func() time.Time
}

// NewStore returns an empty store whose clock, the database's in the
// real one, is now.
func NewStore(now func() time.Time) *Store {
	empty := data{scheduled: map[uuid.UUID]scheduledmessages.Scheduled{}, proposals: map[uuid.UUID]scheduledmessages.Proposal{}}
	return &Store{now: now, m: moduletest.NewMemory(empty, data.clone)}
}

var _ scheduledmessages.Store = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// Events returns the committed events.
func (s *Store) Events() []scheduledmessages.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// InTx implements scheduledmessages.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, scheduledmessages.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m, now: s.now}) })
}

// Emit implements scheduledmessages.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e scheduledmessages.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, e)
	return nil
}

// errNotScheduled is the fake's answer to a new message in another state
// than scheduled, which the table's checks refuse: a failure comes only
// with an update.
var errNotScheduled = errors.New("scheduledmessagestest: a new message is scheduled")

// InsertScheduled implements scheduledmessages.Store.
func (s *Store) InsertScheduled(_ context.Context, m scheduledmessages.Scheduled) error {
	if m.State != scheduledmessages.StateScheduled {
		return errNotScheduled
	}
	defer s.lock()()
	s.data().scheduled[m.ID] = m
	return nil
}

// Scheduled implements scheduledmessages.Store.
func (s *Store) Scheduled(_ context.Context, userID, id uuid.UUID) (scheduledmessages.Scheduled, error) {
	defer s.lock()()
	m, ok := s.data().scheduled[id]
	if !ok || m.UserID != userID {
		return scheduledmessages.Scheduled{}, scheduledmessages.ErrNotFound
	}
	return m, nil
}

// ScheduledForUpdate implements scheduledmessages.Store.
func (s *Store) ScheduledForUpdate(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Scheduled, error) {
	return s.Scheduled(ctx, userID, id)
}

// UpdateScheduled implements scheduledmessages.Store: what the message
// was scheduled as (owner, key, place, priority, creation) stays.
func (s *Store) UpdateScheduled(_ context.Context, m scheduledmessages.Scheduled) error {
	defer s.lock()()
	old, ok := s.data().scheduled[m.ID]
	if !ok {
		return scheduledmessages.ErrNotFound
	}
	m.UserID, m.KeyID, m.Place, m.AlsoInChannel, m.Priority, m.CreatedAt = old.UserID, old.KeyID, old.Place, old.AlsoInChannel, old.Priority, old.CreatedAt
	s.data().scheduled[m.ID] = m
	return nil
}

// DeleteScheduled implements scheduledmessages.Store.
func (s *Store) DeleteScheduled(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().scheduled, id)
	return nil
}

// ScheduledOf implements scheduledmessages.Store.
func (s *Store) ScheduledOf(_ context.Context, l module.Listing) ([]scheduledmessages.Scheduled, error) {
	defer s.lock()()
	return moduletest.Keyed(s.data().scheduled, l, false, func(m scheduledmessages.Scheduled) (moduletest.Item, time.Time) {
		return moduletest.Item{ID: m.ID, User: m.UserID, Channel: m.ChannelID}, m.SendAt
	}), nil
}

// CountScheduled implements scheduledmessages.Store.
func (s *Store) CountScheduled(_ context.Context, userID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().scheduled, func(m scheduledmessages.Scheduled) bool { return m.UserID == userID }), nil
}

// ClaimScheduled implements scheduledmessages.Store.
func (s *Store) ClaimScheduled(_ context.Context, lease time.Duration, newID uuid.UUID) (scheduledmessages.Scheduled, bool, error) {
	defer s.lock()()
	now := s.now()
	var due []scheduledmessages.Scheduled
	for _, m := range s.data().scheduled {
		if m.State == scheduledmessages.StateScheduled && !m.SendAt.After(now) && !m.ClaimedUntil.After(now) {
			due = append(due, m)
		}
	}
	if len(due) == 0 {
		return scheduledmessages.Scheduled{}, false, scheduledmessages.ErrNotFound
	}
	m := slices.MinFunc(due, func(a, b scheduledmessages.Scheduled) int { return a.SendAt.Compare(b.SendAt) })
	retry := !m.ClaimedUntil.IsZero()
	if m.MessageID == (uuid.UUID{}) {
		m.MessageID = newID
	}
	m.ClaimedUntil = now.Add(lease)
	s.data().scheduled[m.ID] = m
	return m, retry, nil
}

// CountOf implements scheduledmessages.Store.
func (s *Store) CountOf(_ context.Context, userID uuid.UUID, channels []uuid.UUID) (int, int, error) {
	defer s.lock()()
	in := func(m scheduledmessages.Scheduled) bool {
		return m.UserID == userID && (channels == nil || slices.Contains(channels, m.ChannelID))
	}
	failed := moduletest.Count(s.data().scheduled, func(m scheduledmessages.Scheduled) bool { return in(m) && m.State == scheduledmessages.StateFailed })
	return moduletest.Count(s.data().scheduled, in), failed, nil
}

// AllOf implements scheduledmessages.Store.
func (s *Store) AllOf(_ context.Context, userID uuid.UUID) ([]scheduledmessages.Scheduled, error) {
	defer s.lock()()
	return moduletest.ListOf(s.data().scheduled, userID, uuid.Nil(), nil, 1<<30, func(m scheduledmessages.Scheduled) moduletest.Item {
		return moduletest.Item{ID: m.ID, User: m.UserID, Channel: m.ChannelID}
	}), nil
}

// ErasePerson implements scheduledmessages.Store.
func (s *Store) ErasePerson(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().scheduled, func(_ uuid.UUID, m scheduledmessages.Scheduled) bool { return m.UserID == userID })
	maps.DeleteFunc(s.data().proposals, func(_ uuid.UUID, m scheduledmessages.Proposal) bool { return m.UserID == userID || m.OwnerID == userID })
	return nil
}
