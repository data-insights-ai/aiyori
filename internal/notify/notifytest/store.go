// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notifytest has in-memory fakes of the notify module's ports, for
// the tests of the service and of its HTTP adapter.
package notifytest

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
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

type data struct {
	settings      map[uuid.UUID]notify.Settings
	channels      map[[2]uuid.UUID]notify.ChannelSettings
	notifications map[uuid.UUID]notify.Notification
	events        []notify.Event
	// reads counts the lookups of settings by person and of everyone's
	// keywords (SettingsReads).
	reads int
	// transactions counts the committed InTx (Transactions).
	transactions int
}

func (d data) clone() data {
	return data{
		settings: maps.Clone(d.settings), channels: maps.Clone(d.channels),
		notifications: maps.Clone(d.notifications), events: slices.Clone(d.events), reads: d.reads, transactions: d.transactions,
	}
}

// The store is every part's.
var (
	_ inbox.Store        = (*Store)(nil)
	_ preferences.Store  = (*Store)(nil)
	_ availability.Store = (*Store)(nil)
	_ fanout.Store       = (*Store)(nil)
)

// Store is an in-memory notify.Store. InTx works on a copy and keeps it
// only when fn succeeds, like a transaction; events count once it commits.
type Store struct {
	mu   *sync.Mutex
	data *data
	inTx bool
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, data: &data{
		settings: map[uuid.UUID]notify.Settings{}, channels: map[[2]uuid.UUID]notify.ChannelSettings{},
		notifications: map[uuid.UUID]notify.Notification{},
	}}
}

func (s *Store) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements notify.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, notify.Store) error) error {
	defer s.lock()()
	copied := s.data.clone()
	if err := fn(ctx, &Store{data: &copied, inTx: true}); err != nil {
		return err
	}
	copied.transactions++
	*s.data = copied
	return nil
}

// Emit implements notify.Store: in a transaction only, as the outbox
// writes.
func (s *Store) Emit(_ context.Context, e notify.Event) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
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

// SettingsOf implements notify.Store.
func (s *Store) SettingsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]notify.Settings, error) {
	defer s.lock()()
	s.data.reads++
	out := map[uuid.UUID]notify.Settings{}
	for _, id := range ids {
		if st, ok := s.data.settings[id]; ok {
			out[id] = st
		}
	}
	return out, nil
}

// SettingsReads is how often settings were read, by person (SettingsOf)
// or of everyone with keywords (KeywordSettings): a test of what a
// delivery costs compares it.
func (s *Store) SettingsReads() int {
	defer s.lock()()
	return s.data.reads
}

// Transactions is how many InTx committed.
func (s *Store) Transactions() int {
	defer s.lock()()
	return s.data.transactions
}

// KeywordSettings implements notify.Store.
func (s *Store) KeywordSettings(context.Context) ([]notify.Settings, error) {
	defer s.lock()()
	s.data.reads++
	return s.keywordSettings(), nil
}

// keywordSettings: the caller holds the lock.
func (s *Store) keywordSettings() []notify.Settings {
	var out []notify.Settings
	for _, st := range s.data.settings {
		if len(st.Keywords) > 0 {
			out = append(out, st)
		}
	}
	slices.SortFunc(out, func(a, b notify.Settings) int { return a.UserID.Compare(b.UserID) })
	return out
}

// KeywordHolders implements notify.Store.
func (s *Store) KeywordHolders(_ context.Context, most int) (int, error) {
	defer s.lock()()
	return min(len(s.keywordSettings()), most), nil
}

// PushAllCandidates implements notify.Store by the rule of the query:
// the person's push level, else level, is all, or the override's.
func (s *Store) PushAllCandidates(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	return s.pushAllCandidates(channelID), nil
}

// pushAllCandidates: the caller holds the lock.
func (s *Store) pushAllCandidates(channelID uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for id, st := range s.data.settings {
		if cmp.Or(st.PushLevel, st.Level) == notify.LevelAll {
			out = append(out, id)
		}
	}
	for key, c := range s.data.channels {
		if key[1] == channelID && cmp.Or(c.PushLevel, c.Level) == notify.LevelAll {
			out = append(out, key[0])
		}
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return slices.Compact(out)
}

// PushAllCandidateCount implements notify.Store.
func (s *Store) PushAllCandidateCount(_ context.Context, channelID uuid.UUID, most int) (int, error) {
	defer s.lock()()
	return min(len(s.pushAllCandidates(channelID)), most), nil
}

// SaveSettings implements notify.Store.
func (s *Store) SaveSettings(_ context.Context, st notify.Settings, _ time.Time) error {
	defer s.lock()()
	s.data.settings[st.UserID] = st
	return nil
}

// SettingsChangingBetween implements notify.Store.
func (s *Store) SettingsChangingBetween(_ context.Context, since, until time.Time) ([]notify.Settings, error) {
	defer s.lock()()
	var out []notify.Settings
	for _, st := range s.data.settings {
		if st.Schedule.Enabled || (st.DNDUntil.After(since) && !st.DNDUntil.After(until)) {
			out = append(out, st)
		}
	}
	return out, nil
}

// LockSettings implements notify.Store: in a transaction only, which
// stores the defaults of a person without settings, as the row the lock
// needs; the fake runs one transaction at a time, so it holds nothing.
func (s *Store) LockSettings(_ context.Context, userID uuid.UUID, _ time.Time) (notify.Settings, error) {
	if !s.inTx {
		return notify.Settings{}, errors.New("notifytest: LockSettings outside InTx")
	}
	st, ok := s.data.settings[userID]
	if !ok {
		st = notify.DefaultSettings(userID)
		s.data.settings[userID] = st
	}
	return st, nil
}

// ChannelSettingsOfUser implements notify.Store.
func (s *Store) ChannelSettingsOfUser(_ context.Context, userID uuid.UUID) ([]notify.ChannelSettings, error) {
	defer s.lock()()
	out := []notify.ChannelSettings{}
	for key, c := range s.data.channels {
		if key[0] == userID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b notify.ChannelSettings) int { return a.ChannelID.Compare(b.ChannelID) })
	return out, nil
}

// ChannelSettingsOf implements notify.Store.
func (s *Store) ChannelSettingsOf(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]notify.ChannelSettings, error) {
	defer s.lock()()
	out := map[uuid.UUID]notify.ChannelSettings{}
	for _, id := range ids {
		if c, ok := s.data.channels[[2]uuid.UUID{id, channelID}]; ok {
			out[id] = c
		}
	}
	return out, nil
}

// SaveChannelSettings implements notify.Store.
func (s *Store) SaveChannelSettings(_ context.Context, userID uuid.UUID, c notify.ChannelSettings) error {
	defer s.lock()()
	key := [2]uuid.UUID{userID, c.ChannelID}
	if c.None() {
		delete(s.data.channels, key)
		return nil
	}
	s.data.channels[key] = c
	return nil
}
