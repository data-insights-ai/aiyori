// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package holdstest holds in-memory fakes of the holds module's stores,
// the holds (Store) and their exports (Exports), on one state, for tests
// without a database.
package holdstest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// state is what both stores share; mu guards it, and a transaction holds
// it throughout, as the holds lock and a row lock would.
type state struct {
	mu       sync.Mutex
	holds    map[uuid.UUID]holds.Hold
	settings holds.Settings
	exports  map[uuid.UUID]export.Export
	steps    []holds.Step
	// Events are the holds whose change was told, in order; Jobs the
	// exports queued; Locks how often the holds lock was taken.
	events []uuid.UUID
	jobs   []uuid.UUID
	locks  int
}

// Store implements holds.Store.
type Store struct {
	s    *state
	inTx bool
}

// Exports implements export.Store on the same state.
type Exports struct {
	s    *state
	inTx bool
}

// New returns both stores on one empty state.
func New() (*Store, *Exports) {
	s := &state{holds: map[uuid.UUID]holds.Hold{}, exports: map[uuid.UUID]export.Export{}}
	return &Store{s: s}, &Exports{s: s}
}

func (s *state) lock(inTx bool) func() {
	if inTx {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// Told are the holds whose change the compliance accounts were told of.
func (s *Store) Told() []uuid.UUID {
	defer s.s.lock(false)()
	return slices.Clone(s.s.events)
}

// Locks is how often a change took the holds lock.
func (s *Store) Locks() int {
	defer s.s.lock(false)()
	return s.s.locks
}

// Jobs are the exports queued.
func (s *Exports) Jobs() []uuid.UUID {
	defer s.s.lock(false)()
	return slices.Clone(s.s.jobs)
}

// InTx implements holds.Store: the writes stay only when fn succeeds.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, holds.Store) error) error {
	s.s.mu.Lock()
	defer s.s.mu.Unlock()
	saved := s.s.clone()
	if err := fn(ctx, &Store{s: s.s, inTx: true}); err != nil {
		s.s.restore(saved)
		return err
	}
	return nil
}

// snapshot is what a failed transaction restores.
type snapshot struct {
	holds    map[uuid.UUID]holds.Hold
	settings holds.Settings
	exports  map[uuid.UUID]export.Export
	steps    []holds.Step
	events   []uuid.UUID
	jobs     []uuid.UUID
	locks    int
}

func (s *state) clone() snapshot {
	return snapshot{
		holds: maps.Clone(s.holds), settings: s.settings, exports: maps.Clone(s.exports), steps: slices.Clone(s.steps),
		events: slices.Clone(s.events), jobs: slices.Clone(s.jobs), locks: s.locks,
	}
}

func (s *state) restore(c snapshot) {
	s.holds, s.settings, s.exports, s.steps, s.events, s.jobs, s.locks = c.holds, c.settings, c.exports, c.steps, c.events, c.jobs, c.locks
}

// LockHolds implements holds.Store: in a transaction only, which already
// runs alone.
func (s *Store) LockHolds(context.Context) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.s.locks++
	return nil
}

// InsertHold implements holds.Store: a new hold is active at version 1,
// as the table's defaults make it.
func (s *Store) InsertHold(_ context.Context, h holds.Hold) error {
	defer s.s.lock(s.inTx)()
	h.ReleasedBy, h.ReleasedAt, h.Version = uuid.UUID{}, time.Time{}, 1
	s.s.holds[h.ID] = clone(h)
	return nil
}

// UpdateHold implements holds.Store.
func (s *Store) UpdateHold(_ context.Context, h holds.Hold, read int) (bool, error) {
	defer s.s.lock(s.inTx)()
	cur, ok := s.s.holds[h.ID]
	if !ok || cur.Version != read || !cur.Active() {
		return false, nil
	}
	cur.Matter, cur.Description, cur.Custodians, cur.Channels, cur.From, cur.To = h.Matter, h.Description, h.Custodians, h.Channels, h.From, h.To
	cur.UpdatedAt, cur.Version = h.UpdatedAt, cur.Version+1
	s.s.holds[h.ID] = clone(cur)
	return true, nil
}

// ReleaseHold implements holds.Store.
func (s *Store) ReleaseHold(_ context.Context, id, by uuid.UUID, at time.Time) (bool, error) {
	defer s.s.lock(s.inTx)()
	cur, ok := s.s.holds[id]
	if !ok || !cur.Active() {
		return false, nil
	}
	cur.ReleasedBy, cur.ReleasedAt, cur.UpdatedAt, cur.Version = by, at, at, cur.Version+1
	s.s.holds[id] = cur
	return true, nil
}

// Hold implements holds.Store.
func (s *Store) Hold(_ context.Context, id uuid.UUID) (holds.Hold, error) {
	defer s.s.lock(s.inTx)()
	return s.s.hold(id)
}

func (s *state) hold(id uuid.UUID) (holds.Hold, error) {
	h, ok := s.holds[id]
	if !ok {
		return holds.Hold{}, holds.ErrNotFound
	}
	return clone(h), nil
}

// Holds implements holds.Store.
func (s *Store) Holds(_ context.Context, before uuid.UUID, limit int) ([]holds.Hold, error) {
	defer s.s.lock(s.inTx)()
	out := s.s.where(func(h holds.Hold) bool { return h.ID.Compare(before) < 0 })
	slices.Reverse(out)
	return out[:min(limit, maxPage, len(out))], nil
}

// ActiveHolds implements holds.Store.
func (s *Store) ActiveHolds(context.Context) ([]holds.Hold, error) {
	defer s.s.lock(s.inTx)()
	return s.s.where(holds.Hold.Active), nil
}

// HoldsOfCustodian implements holds.Store.
func (s *Store) HoldsOfCustodian(_ context.Context, person uuid.UUID) ([]holds.Hold, error) {
	defer s.s.lock(s.inTx)()
	return s.s.where(func(h holds.Hold) bool { return slices.Contains(h.Rule().Custodians, person) }), nil
}

// where lists the holds keep takes, by id.
func (s *state) where(keep func(holds.Hold) bool) []holds.Hold {
	var out []holds.Hold
	for _, id := range slices.SortedFunc(maps.Keys(s.holds), uuid.UUID.Compare) {
		if h := s.holds[id]; keep(h) {
			out = append(out, clone(h))
		}
	}
	return out
}

// EraseCustodian implements holds.Store.
func (s *Store) EraseCustodian(_ context.Context, person uuid.UUID) error {
	defer s.s.lock(s.inTx)()
	for id, h := range s.s.holds {
		if h.Active() {
			continue
		}
		// A copy: a transaction's snapshot shares the custodians.
		h = clone(h)
		for i, c := range h.Custodians {
			if c.PersonID == person {
				h.Custodians[i].Name, h.Custodians[i].Email = "", ""
			}
		}
		s.s.holds[id] = h
	}
	return nil
}

// ForgetActor implements holds.Store.
func (s *Store) ForgetActor(_ context.Context, person uuid.UUID) error {
	defer s.s.lock(s.inTx)()
	for id, h := range s.s.holds {
		if h.CreatedBy == person {
			h.CreatedBy = uuid.UUID{}
		}
		if h.ReleasedBy == person {
			h.ReleasedBy = uuid.UUID{}
		}
		s.s.holds[id] = h
	}
	if s.s.settings.UpdatedBy == person {
		s.s.settings.UpdatedBy = uuid.UUID{}
	}
	for i, st := range s.s.steps {
		if st.ActorID == person {
			s.s.steps[i].ActorID = uuid.UUID{}
		}
	}
	return nil
}

// Settings implements holds.Store.
func (s *Store) Settings(context.Context) (holds.Settings, error) {
	defer s.s.lock(s.inTx)()
	return s.s.settings, nil
}

// SaveSettings implements holds.Store.
func (s *Store) SaveSettings(_ context.Context, set holds.Settings) error {
	defer s.s.lock(s.inTx)()
	s.s.settings = set
	return nil
}

// Changed implements holds.Store: in a transaction only, as the outbox
// writes.
func (s *Store) Changed(_ context.Context, holdID uuid.UUID, _ []uuid.UUID) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	s.s.events = append(s.s.events, holdID)
	return nil
}

// maxPage is the most holds or exports one page lists, as the postgres
// store bounds it.
const maxPage = 200

// clone copies what h names, in the order the postgres store reads it:
// custodians by name, then id, and channels by id, never nil.
func clone(h holds.Hold) holds.Hold {
	h.Custodians, h.Channels = append([]holds.Custodian{}, h.Custodians...), append([]uuid.UUID{}, h.Channels...)
	slices.SortFunc(h.Custodians, func(a, b holds.Custodian) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), a.PersonID.Compare(b.PersonID))
	})
	slices.SortFunc(h.Channels, uuid.UUID.Compare)
	return h
}

// InsertStep implements holds.Store: in a transaction only.
func (s *Store) InsertStep(_ context.Context, st holds.Step) error { return s.s.insertStep(s.inTx, st) }

// InsertStep implements export.Store: in a transaction only.
func (s *Exports) InsertStep(_ context.Context, st holds.Step) error {
	return s.s.insertStep(s.inTx, st)
}

func (s *state) insertStep(inTx bool, st holds.Step) error {
	if !inTx {
		return moduletest.ErrOutsideTx
	}
	s.steps = append(s.steps, st)
	return nil
}

// Steps implements holds.Store.
func (s *Store) Steps(_ context.Context, holdID uuid.UUID) ([]holds.Step, error) {
	defer s.s.lock(s.inTx)()
	var out []holds.Step
	for _, st := range slices.Backward(s.s.steps) {
		if st.HoldID == holdID && len(out) < holds.MaxSteps {
			out = append(out, st)
		}
	}
	return out, nil
}
