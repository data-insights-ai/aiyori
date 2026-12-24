// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package memorytest holds in-memory fakes of the memory module's ports
// for the service's and the adapter's tests.
package memorytest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

type data struct {
	entries    map[uuid.UUID]memory.Entry
	notes      map[uuid.UUID]memory.Note
	rejections map[uuid.UUID]memory.Rejection
	kept       []memory.KeptEntry
	events     []memory.Event
	notices    []notify.Message
}

func (d data) clone() data {
	return data{
		entries: maps.Clone(d.entries), notes: maps.Clone(d.notes), rejections: maps.Clone(d.rejections), kept: slices.Clone(d.kept),
		events: slices.Clone(d.events), notices: slices.Clone(d.notices),
	}
}

// Store is an in-memory memory.Store (moduletest.Memory): a failed
// transaction changes nothing, and events count only when theirs commits.
type Store struct{ m *moduletest.Memory[data] }

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{entries: map[uuid.UUID]memory.Entry{}, notes: map[uuid.UUID]memory.Note{}}, data.clone)}
}

var _ memory.Store = (*Store)(nil)

// errDuplicate is the fake's answer to a second row of one id, which the
// tables' primary keys refuse.
var errDuplicate = errors.New("memorytest: an id stored already")

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// Events returns the committed events.
func (s *Store) Events() []memory.Event {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// Notices returns what the committed transactions asked notify for.
func (s *Store) Notices() []notify.Message {
	defer s.lock()()
	return slices.Clone(s.data().notices)
}

// InTx implements memory.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, memory.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m}) })
}

// Emit implements memory.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e memory.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, e)
	return nil
}

// Notify implements memory.Store: in a transaction only.
func (s *Store) Notify(_ context.Context, m notify.Message) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().notices = append(s.data().notices, m)
	return nil
}

// InsertEntry implements memory.Store.
func (s *Store) InsertEntry(_ context.Context, e memory.Entry) error {
	defer s.lock()()
	if _, ok := s.data().entries[e.ID]; ok {
		// As the postgres store answers a fixed id stored meanwhile.
		return fmt.Errorf("%w: %w", memory.ErrConflict, errDuplicate)
	}
	if err := checked(e); err != nil {
		return err
	}
	s.data().entries[e.ID] = e
	return nil
}

// Entry implements memory.Store.
func (s *Store) Entry(_ context.Context, id uuid.UUID) (memory.Entry, error) {
	defer s.lock()()
	e, ok := s.data().entries[id]
	if !ok {
		return memory.Entry{}, memory.ErrNotFound
	}
	return e, nil
}

// EntryForUpdate implements memory.Store.
func (s *Store) EntryForUpdate(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	return s.Entry(ctx, id)
}

// UpdateEntry implements memory.Store: the channel, kind, link, proposer
// and creation stay.
func (s *Store) UpdateEntry(_ context.Context, e memory.Entry) error {
	defer s.lock()()
	old, ok := s.data().entries[e.ID]
	if !ok {
		return memory.ErrNotFound
	}
	e.ChannelID, e.Kind, e.MessageID, e.MessageAt, e.ProposedBy, e.RequestedBy, e.CreatedAt =
		old.ChannelID, old.Kind, old.MessageID, old.MessageAt, old.ProposedBy, old.RequestedBy, old.CreatedAt
	e.By, e.Acting, e.Foreign = old.By, old.Acting, old.Foreign
	if err := checked(e); err != nil {
		return err
	}
	s.data().entries[e.ID] = e
	return nil
}

// DeleteEntry implements memory.Store.
func (s *Store) DeleteEntry(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().entries, id)
	return nil
}

// sorted are the entries that keep, by id.
func (s *Store) sorted(keep func(memory.Entry) bool) []memory.Entry {
	var out []memory.Entry
	for _, e := range s.data().entries {
		if keep(e) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b memory.Entry) int { return a.ID.Compare(b.ID) })
	return out
}

// EntriesOf implements memory.Store.
func (s *Store) EntriesOf(_ context.Context, channelID uuid.UUID, f memory.Filter, after uuid.UUID, limit int) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		return e.ChannelID == channelID && f.Keeps(e) && f.Past(e.ID, after)
	})
	if f.Newest {
		slices.Reverse(out)
	}
	return out[:min(limit, len(out))], nil
}

// CountEntries implements memory.Store.
func (s *Store) CountEntries(_ context.Context, channelID uuid.UUID) (all, proposed int, err error) {
	defer s.lock()()
	for _, e := range s.data().entries {
		if e.ChannelID == channelID {
			all++
			if !e.InEffect() {
				proposed++
			}
		}
	}
	return all, proposed, nil
}

// Remembered implements memory.Store.
func (s *Store) Remembered(_ context.Context, channelID uuid.UUID, limit int) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		return e.ChannelID == channelID && e.InEffect() && !e.Closed()
	})
	slices.Reverse(out)
	return out[:min(limit, len(out))], nil
}

// FollowUpsDue implements memory.Store.
func (s *Store) FollowUpsDue(_ context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, after uuid.UUID, limit int) ([]memory.Entry, error) {
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		at := e.DueAt
		if kind == memory.KindQuestion {
			at = cmp.Or(e.ConfirmedAt, e.CreatedAt)
		}
		return e.ChannelID == channelID && e.Kind == kind && e.InEffect() && !e.Closed() &&
			e.OwnerID != (uuid.UUID{}) && !at.IsZero() && !at.Before(from) && at.Before(to) && e.ID.Compare(after) > 0
	})
	return out[:min(limit, len(out))], nil
}

// ExpiringEntries implements memory.Store: in a transaction only.
func (s *Store) ExpiringEntries(_ context.Context, x memory.Expiry, after uuid.UUID, limit int) ([]memory.Entry, error) {
	if !s.m.InTx() {
		return nil, moduletest.ErrOutsideTx
	}
	defer s.lock()()
	out := s.sorted(func(e memory.Entry) bool {
		return e.ID.Compare(after) > 0 && e.MessageAt.Before(x.Before) && (x.Channel == (uuid.UUID{}) || e.ChannelID == x.Channel)
	})
	return out[:min(limit, len(out))], nil
}

// DeleteEntries implements memory.Store.
func (s *Store) DeleteEntries(_ context.Context, ids []uuid.UUID) error {
	defer s.lock()()
	for _, id := range ids {
		delete(s.data().entries, id)
	}
	return nil
}

// InsertNote implements memory.Store.
func (s *Store) InsertNote(_ context.Context, n memory.Note) error {
	defer s.lock()()
	if _, ok := s.data().notes[n.ID]; ok {
		return errDuplicate
	}
	s.data().notes[n.ID] = n
	return nil
}

// Note implements memory.Store.
func (s *Store) Note(_ context.Context, userID, id uuid.UUID) (memory.Note, error) {
	defer s.lock()()
	n, ok := s.data().notes[id]
	if !ok || n.UserID != userID {
		return memory.Note{}, memory.ErrNotFound
	}
	return n, nil
}

// UpdateNote implements memory.Store: the person's note changes its text
// and time only.
func (s *Store) UpdateNote(_ context.Context, n memory.Note) error {
	defer s.lock()()
	old, ok := s.data().notes[n.ID]
	if !ok || old.UserID != n.UserID {
		return memory.ErrNotFound
	}
	old.Text, old.UpdatedAt = n.Text, n.UpdatedAt
	s.data().notes[n.ID] = old
	return nil
}

// DeleteNote implements memory.Store.
func (s *Store) DeleteNote(_ context.Context, userID, id uuid.UUID) error {
	defer s.lock()()
	if n, ok := s.data().notes[id]; ok && n.UserID == userID {
		delete(s.data().notes, id)
	}
	return nil
}

// NotesOf implements memory.Store.
func (s *Store) NotesOf(_ context.Context, userID, assistantID uuid.UUID) ([]memory.Note, error) {
	defer s.lock()()
	return s.notes(func(n memory.Note) bool { return n.UserID == userID && n.AssistantID == assistantID }), nil
}

func (s *Store) notes(keep func(memory.Note) bool) []memory.Note {
	out := []memory.Note{}
	for _, n := range s.data().notes {
		if keep(n) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b memory.Note) int { return a.ID.Compare(b.ID) })
	return out
}

// PersonalData implements memory.Store.
func (s *Store) PersonalData(_ context.Context, userID uuid.UUID) (memory.PersonalData, error) {
	defer s.lock()()
	return memory.PersonalData{
		Notes: s.notes(func(n memory.Note) bool { return n.UserID == userID }),
		Entries: s.sorted(func(e memory.Entry) bool {
			return slices.Contains(e.People(), userID)
		}),
	}, nil
}

// ErasePerson implements memory.Store: in a transaction only.
func (s *Store) ErasePerson(_ context.Context, userID uuid.UUID, unheld []uuid.UUID) (int, error) {
	if !s.m.InTx() {
		return 0, moduletest.ErrOutsideTx
	}
	defer s.lock()()
	for id, n := range s.data().notes {
		if n.UserID == userID {
			delete(s.data().notes, id)
		}
	}
	s.forgetNames([]uuid.UUID{userID}, unheld)
	return len(s.sorted(func(e memory.Entry) bool {
		return slices.Contains(e.People(), userID)
	})), nil
}

// ForgetErased implements memory.Store: in a transaction only.
func (s *Store) ForgetErased(_ context.Context, people, unheld []uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	defer s.lock()()
	s.forgetNames(people, unheld)
	return nil
}

// forgetNames makes those of the entries in unheld name people no more;
// the caller holds the lock.
func (s *Store) forgetNames(people, unheld []uuid.UUID) {
	for id, e := range s.data().entries {
		if slices.Contains(people, e.OwnerID) {
			e.ReminderID = uuid.UUID{}
		}
		for _, field := range []*uuid.UUID{&e.OwnerID, &e.ProposedBy, &e.RequestedBy, &e.ConfirmedBy} {
			if slices.Contains(unheld, id) && slices.Contains(people, *field) {
				*field = uuid.UUID{}
			}
		}
		s.data().entries[id] = e
	}
}

// NamingEntries implements memory.Store.
func (s *Store) NamingEntries(_ context.Context, people []uuid.UUID) ([]memory.Entry, error) {
	defer s.lock()()
	return s.sorted(func(e memory.Entry) bool {
		return slices.ContainsFunc(e.People(), func(id uuid.UUID) bool { return id != (uuid.UUID{}) && slices.Contains(people, id) })
	}), nil
}

// ForgetMessage implements memory.Store.
func (s *Store) ForgetMessage(_ context.Context, messageID uuid.UUID, at time.Time) (dropped, unlinked []memory.Entry, err error) {
	defer s.lock()()
	for _, e := range s.sorted(func(e memory.Entry) bool { return e.MessageID == messageID }) {
		if !e.InEffect() {
			delete(s.data().entries, e.ID)
			dropped = append(dropped, e)
			continue
		}
		e.MessageID, e.UpdatedAt = uuid.UUID{}, at
		s.data().entries[e.ID] = e
		unlinked = append(unlinked, e)
	}
	return dropped, unlinked, nil
}

// EntriesOfMessage implements memory.Store.
func (s *Store) EntriesOfMessage(_ context.Context, messageID uuid.UUID) ([]memory.Entry, error) {
	defer s.lock()()
	return s.sorted(func(e memory.Entry) bool { return e.MessageID == messageID }), nil
}

// LockHolds implements memory.Store: in a transaction only, which already
// runs alone.
func (s *Store) LockHolds(context.Context) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	return nil
}

// NamedPeople implements memory.Store.
func (s *Store) NamedPeople(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, e := range s.data().entries {
		for _, id := range []uuid.UUID{e.OwnerID, e.ProposedBy, e.RequestedBy, e.ConfirmedBy} {
			if id.Compare(after) > 0 && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}
