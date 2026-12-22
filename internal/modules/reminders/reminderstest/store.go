// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reminderstest has in-memory fakes of the reminders module's
// Store and of identity's accounts, and Harness, the module on the real
// chat service, for its tests and those of the modules that need it.
package reminderstest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

type data struct {
	reminders map[uuid.UUID]reminders.Reminder
	events    []reminders.Event
	notices   []notify.Message
}

func (d data) clone() data {
	return data{reminders: maps.Clone(d.reminders), events: slices.Clone(d.events), notices: slices.Clone(d.notices)}
}

// Store is an in-memory reminders.Store (moduletest.Memory): events count
// only when their transaction commits.
type Store struct {
	m   *moduletest.Memory[data]
	now func() time.Time
}

// NewStore returns an empty store whose clock, the database's in the
// real one, is now.
func NewStore(now func() time.Time) *Store {
	return &Store{now: now, m: moduletest.NewMemory(data{reminders: map[uuid.UUID]reminders.Reminder{}}, data.clone)}
}

var _ reminders.Store = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// Events returns the committed events.
func (s *Store) Events() []reminders.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// InTx implements reminders.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, reminders.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m, now: s.now}) })
}

// Emit implements reminders.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e reminders.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, e)
	return nil
}

// Notify implements reminders.Store: in a transaction only.
func (s *Store) Notify(_ context.Context, m notify.Message) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().notices = append(s.data().notices, m)
	return nil
}

// Notices returns what the committed transactions asked notify for.
func (s *Store) Notices() []notify.Message {
	defer s.lock()()
	return slices.Clone(s.data().notices)
}

// errInvalid is the fake's answer to a reminder the table's checks
// refuse: about a message in a channel, or with a text.
var errInvalid = errors.New("reminderstest: a reminder outside the table's checks")

// InsertReminder implements reminders.Store: a new reminder waits.
func (s *Store) InsertReminder(_ context.Context, r reminders.Reminder) error {
	if (r.ChannelID == uuid.UUID{}) != (r.MessageID == uuid.UUID{}) || (r.MessageID == uuid.UUID{} && r.Text == "") {
		return errInvalid
	}
	defer s.lock()()
	r.DueAt = time.Time{}
	s.data().reminders[r.ID] = r
	return nil
}

// Reminder implements reminders.Store.
func (s *Store) Reminder(_ context.Context, userID, id uuid.UUID) (reminders.Reminder, error) {
	defer s.lock()()
	r, ok := s.data().reminders[id]
	if !ok || r.UserID != userID {
		return reminders.Reminder{}, reminders.ErrNotFound
	}
	return r, nil
}

// ReminderForUpdate implements reminders.Store.
func (s *Store) ReminderForUpdate(ctx context.Context, userID, id uuid.UUID) (reminders.Reminder, error) {
	return s.Reminder(ctx, userID, id)
}

// UpdateReminder implements reminders.Store: the text, the time and
// whether it is due change.
func (s *Store) UpdateReminder(_ context.Context, r reminders.Reminder) error {
	defer s.lock()()
	old, ok := s.data().reminders[r.ID]
	if !ok {
		return reminders.ErrNotFound
	}
	old.Text, old.RemindAt, old.DueAt = r.Text, r.RemindAt, r.DueAt
	s.data().reminders[r.ID] = old
	return nil
}

// DeleteReminder implements reminders.Store.
func (s *Store) DeleteReminder(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().reminders, id)
	return nil
}

// RemindersOf implements reminders.Store.
func (s *Store) RemindersOf(_ context.Context, l module.Listing, due *bool) ([]reminders.Reminder, error) {
	defer s.lock()()
	rows := maps.Collect(func(yield func(uuid.UUID, reminders.Reminder) bool) {
		for id, r := range s.data().reminders {
			if (due == nil || r.Due() == *due) && !yield(id, r) {
				return
			}
		}
	})
	return moduletest.Keyed(rows, l, false, func(r reminders.Reminder) (moduletest.Item, time.Time) {
		return moduletest.Item{ID: r.ID, User: r.UserID, Channel: r.ChannelID}, r.RemindAt
	}), nil
}

// CountReminders implements reminders.Store.
func (s *Store) CountReminders(_ context.Context, userID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().reminders, func(r reminders.Reminder) bool { return r.UserID == userID && !r.ForItem }), nil
}

// CountItemReminders implements reminders.Store.
func (s *Store) CountItemReminders(_ context.Context, userID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().reminders, func(r reminders.Reminder) bool { return r.UserID == userID && r.ForItem }), nil
}

// CountRemindersSetBy implements reminders.Store.
func (s *Store) CountRemindersSetBy(_ context.Context, assistantID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().reminders, func(r reminders.Reminder) bool { return r.SetBy == assistantID && !r.Due() }), nil
}

// CountDue implements reminders.Store.
func (s *Store) CountDue(_ context.Context, userID uuid.UUID, channels []uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().reminders, func(r reminders.Reminder) bool {
		return r.UserID == userID && r.Due() && (channels == nil || slices.Contains(channels, r.ChannelID))
	}), nil
}

// MarkRemindersDue implements reminders.Store.
func (s *Store) MarkRemindersDue(_ context.Context, limit int) ([]reminders.Reminder, error) {
	defer s.lock()()
	now := s.now()
	var due []reminders.Reminder
	for _, r := range s.data().reminders {
		if !r.Due() && !r.RemindAt.After(now) {
			due = append(due, r)
		}
	}
	slices.SortFunc(due, func(a, b reminders.Reminder) int { return a.RemindAt.Compare(b.RemindAt) })
	due = due[:min(limit, len(due))]
	for i := range due {
		due[i].DueAt = now
		s.data().reminders[due[i].ID] = due[i]
	}
	return due, nil
}

// AllOf implements reminders.Store.
func (s *Store) AllOf(_ context.Context, userID uuid.UUID) ([]reminders.Reminder, error) {
	defer s.lock()()
	return moduletest.ListOf(s.data().reminders, userID, uuid.Nil(), nil, 1<<30, func(r reminders.Reminder) moduletest.Item {
		return moduletest.Item{ID: r.ID, User: r.UserID, Channel: r.ChannelID}
	}), nil
}

// ErasePerson implements reminders.Store.
func (s *Store) ErasePerson(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().reminders, func(_ uuid.UUID, r reminders.Reminder) bool { return r.UserID == userID })
	return nil
}
