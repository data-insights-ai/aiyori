// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package datasetstest holds the datasets module's in-memory store, the
// contract every store keeps, and a harness on the real chat service.
package datasetstest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

type fill struct{ dataSet, workflow uuid.UUID }

type agreed struct{ dataSet, person uuid.UUID }

// state is all a Store keeps; InTx copies it, so its values are replaced,
// never changed in place.
type state struct {
	sets       map[uuid.UUID]datasets.DataSet
	rows       map[uuid.UUID]datasets.Row
	kept       map[uuid.UUID]datasets.KeptRow
	fillers    map[fill]datasets.Filler
	agreements map[agreed]string
	policy     datasets.Policy
	events     []datasets.Event
}

func (s state) clone() state {
	return state{
		maps.Clone(s.sets), maps.Clone(s.rows), maps.Clone(s.kept), maps.Clone(s.fillers), maps.Clone(s.agreements), s.policy, slices.Clip(s.events),
	}
}

// Store is a datasets.Store in memory.
type Store struct {
	mu sync.Mutex
	state
	// BeforeTx, when set, runs once before the next transaction begins:
	// what someone else does meanwhile.
	BeforeTx func()
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{state: state{
		map[uuid.UUID]datasets.DataSet{}, map[uuid.UUID]datasets.Row{}, map[uuid.UUID]datasets.KeptRow{}, map[fill]datasets.Filler{},
		map[agreed]string{}, datasets.DefaultPolicy(), nil,
	}}
}

var _ datasets.Store = (*Store)(nil)

type txKey struct{}

var errNoTx = errors.New("datasetstest: outside InTx")

func (s *Store) inTx(ctx context.Context) error {
	if ctx.Value(txKey{}) != s {
		return errNoTx
	}
	return nil
}

// lock is the store's lock, or nothing inside its transaction, which the
// context carries as the postgres store's; the caller calls what it returns.
func (s *Store) lock(ctx context.Context) func() {
	if s.inTx(ctx) == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements datasets.Store: a failed fn leaves nothing behind.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, datasets.Store) error) error {
	if meanwhile := s.BeforeTx; meanwhile != nil {
		s.BeforeTx = nil
		meanwhile()
	}
	defer s.lock(ctx)()
	before := s.clone()
	if err := fn(context.WithValue(ctx, txKey{}, s), s); err != nil {
		s.state = before
		return err
	}
	return nil
}

// Events are the events written so far.
func (s *Store) Events() []datasets.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Emit implements datasets.Store.
func (s *Store) Emit(ctx context.Context, e datasets.Event) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	s.events = append(s.events, e)
	return nil
}

// LockHolds implements datasets.Store.
func (s *Store) LockHolds(ctx context.Context) error { return s.inTx(ctx) }

// Insert implements datasets.Store.
func (s *Store) Insert(ctx context.Context, d datasets.DataSet, limit int) error {
	if err := s.inTx(ctx); err != nil {
		return err
	}
	n := 0
	for _, o := range s.sets {
		if o.ChannelID == d.ChannelID {
			n++
		}
	}
	if n >= limit {
		return fmt.Errorf("%w: the channel has %d data sets, the most it may have", datasets.ErrConflict, limit)
	}
	s.sets[d.ID] = d
	return nil
}

// EmptyTwin implements datasets.Store.
func (s *Store) EmptyTwin(ctx context.Context, d datasets.DataSet) (datasets.DataSet, error) {
	if err := s.inTx(ctx); err != nil {
		return datasets.DataSet{}, err
	}
	filled := map[uuid.UUID]bool{}
	for _, r := range s.rows {
		filled[r.DataSetID] = true
	}
	twins := byID(s.sets, func(o datasets.DataSet) bool {
		return o.ChannelID == d.ChannelID && o.CreatedBy == d.CreatedBy && o.Name == d.Name && slices.Equal(o.Columns, d.Columns) &&
			o.Key == d.Key && o.Audience == d.Audience && !filled[o.ID]
	})
	if len(twins) == 0 {
		return datasets.DataSet{}, datasets.ErrNotFound
	}
	return twins[0], nil
}

// DataSet implements datasets.Store.
func (s *Store) DataSet(ctx context.Context, id uuid.UUID) (datasets.DataSet, error) {
	defer s.lock(ctx)()
	d, ok := s.sets[id]
	if !ok {
		return datasets.DataSet{}, datasets.ErrNotFound
	}
	return d, nil
}

// Lock implements datasets.Store.
func (s *Store) Lock(ctx context.Context, id uuid.UUID) (datasets.DataSet, error) {
	if err := s.inTx(ctx); err != nil {
		return datasets.DataSet{}, err
	}
	return s.DataSet(ctx, id)
}

// Of implements datasets.Store.
func (s *Store) Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]datasets.DataSet, error) {
	defer s.lock(ctx)()
	out := byID(s.sets, func(d datasets.DataSet) bool { return d.ChannelID == channelID && isBefore(d.ID, before) })
	slices.Reverse(out)
	return out[:min(limit, len(out))], nil
}

func (s *Store) change(ctx context.Context, id uuid.UUID, with func(*datasets.DataSet)) error {
	defer s.lock(ctx)()
	if d, ok := s.sets[id]; ok {
		with(&d)
		s.sets[id] = d
	}
	return nil
}

// Update implements datasets.Store.
func (s *Store) Update(ctx context.Context, d datasets.DataSet) error {
	return s.change(ctx, d.ID, func(now *datasets.DataSet) {
		now.Name, now.Columns, now.Key, now.Settings, now.Version = d.Name, d.Columns, d.Key, d.Settings, d.Version
		now.UpdatedAt, now.WidenedAt = d.UpdatedAt, d.WidenedAt
	})
}

// Delete implements datasets.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	defer s.lock(ctx)()
	delete(s.sets, id)
	maps.DeleteFunc(s.rows, func(_ uuid.UUID, r datasets.Row) bool { return r.DataSetID == id })
	maps.DeleteFunc(s.fillers, func(k fill, _ datasets.Filler) bool { return k.dataSet == id })
	maps.DeleteFunc(s.agreements, func(k agreed, _ string) bool { return k.dataSet == id })
	return nil
}

// MarkWritten implements datasets.Store.
func (s *Store) MarkWritten(ctx context.Context, d datasets.DataSet) error {
	return s.change(ctx, d.ID, func(now *datasets.DataSet) {
		now.WrittenAt, now.Minute, now.Writes, now.Failure = d.WrittenAt, d.Minute, d.Writes, datasets.Failure{}
	})
}

// MarkFailed implements datasets.Store.
func (s *Store) MarkFailed(ctx context.Context, id uuid.UUID, f datasets.Failure) error {
	return s.change(ctx, id, func(now *datasets.DataSet) { now.Failure = f })
}

// ClearWritten implements datasets.Store.
func (s *Store) ClearWritten(ctx context.Context, id uuid.UUID) error {
	return s.change(ctx, id, func(now *datasets.DataSet) { now.WrittenAt, now.Failure = time.Time{}, datasets.Failure{} })
}

// Agree implements datasets.Store.
func (s *Store) Agree(ctx context.Context, id, person uuid.UUID, source string, _ time.Time) error {
	defer s.lock(ctx)()
	s.agreements[agreed{id, person}] = source
	return nil
}

// Agreement implements datasets.Store.
func (s *Store) Agreement(ctx context.Context, id, person uuid.UUID) (string, error) {
	defer s.lock(ctx)()
	return s.agreements[agreed{id, person}], nil
}

// Policy implements datasets.Store.
func (s *Store) Policy(ctx context.Context) (datasets.Policy, error) {
	defer s.lock(ctx)()
	return s.policy, nil
}

// SetPolicy implements datasets.Store.
func (s *Store) SetPolicy(ctx context.Context, p datasets.Policy, from int) error {
	defer s.lock(ctx)()
	if s.policy.Version != from {
		return datasets.ErrStale
	}
	s.policy = p
	return nil
}

// NamedPeople implements datasets.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock(ctx)()
	out := []uuid.UUID{s.policy.UpdatedBy}
	for _, d := range s.sets {
		out = append(append(out, d.CreatedBy), d.People...)
	}
	for k := range s.agreements {
		out = append(out, k.person)
	}
	for _, r := range s.rows {
		out = append(out, r.By)
	}
	for _, f := range s.fillers {
		out = append(out, f.AgreedBy)
		if f.Pending != nil {
			out = append(out, f.Pending.By)
		}
	}
	return page(out, after, limit), nil
}

// CreatedBy implements datasets.Store.
func (s *Store) CreatedBy(ctx context.Context, person uuid.UUID) ([]datasets.DataSet, error) {
	defer s.lock(ctx)()
	return byID(s.sets, func(d datasets.DataSet) bool { return d.CreatedBy == person }), nil
}

// Forget implements datasets.Store.
func (s *Store) Forget(ctx context.Context, people []uuid.UUID) error {
	defer s.lock(ctx)()
	gone := func(p uuid.UUID) bool { return slices.Contains(people, p) }
	for id, d := range s.sets {
		if gone(d.CreatedBy) {
			d.CreatedBy = uuid.UUID{}
		}
		d.People = slices.DeleteFunc(slices.Clone(d.People), gone)
		s.sets[id] = d
	}
	for k, f := range s.fillers {
		if gone(f.AgreedBy) {
			f.AgreedBy, f.AttachedAt = uuid.UUID{}, time.Time{}
		}
		s.fillers[k] = f
	}
	maps.DeleteFunc(s.agreements, func(k agreed, _ string) bool { return gone(k.person) })
	if gone(s.policy.UpdatedBy) {
		s.policy.UpdatedBy = uuid.UUID{}
	}
	return nil
}

// HeldChannels implements datasets.Store.
func (s *Store) HeldChannels(ctx context.Context, scope records.HeldScope) ([]uuid.UUID, error) {
	defer s.lock(ctx)()
	var out []uuid.UUID
	for _, r := range s.all() {
		if inScope(scope, r) {
			out = append(out, r.ChannelID)
		}
	}
	return page(out, uuid.UUID{}, len(out)), nil
}

// ReleaseKept implements datasets.Store.
func (s *Store) ReleaseKept(ctx context.Context, scope records.HeldScope) error {
	defer s.lock(ctx)()
	maps.DeleteFunc(s.kept, func(_ uuid.UUID, r datasets.KeptRow) bool { return !inScope(scope, r) })
	return nil
}

func inScope(scope records.HeldScope, r datasets.KeptRow) bool {
	return slices.Contains(scope.Channels, r.ChannelID) || r.By != uuid.UUID{} && slices.Contains(scope.Custodians, r.By)
}

// all are the rows that are there, those kept and the writes that wait.
func (s *Store) all() []datasets.KeptRow {
	out := slices.Collect(maps.Values(s.kept))
	for _, r := range s.rows {
		d := s.sets[r.DataSetID]
		out = append(out, datasets.KeptRow{Row: r, ChannelID: d.ChannelID, Name: d.Name})
	}
	for k, f := range s.fillers {
		if p := f.Pending; p != nil {
			d := s.sets[k.dataSet]
			out = append(out, datasets.KeptRow{
				ID: p.ID, DataSetID: d.ID, By: p.By, WorkflowID: k.workflow, WrittenAt: p.At, ChannelID: d.ChannelID, Name: d.Name, Waits: true,
			})
		}
	}
	return out
}

// isBefore reports whether id comes before the cursor, which is zero for none.
func isBefore(id, cursor uuid.UUID) bool { return cursor == uuid.UUID{} || id.Compare(cursor) < 0 }

// byID are the values that match, by their ids.
func byID[T any](m map[uuid.UUID]T, match func(T) bool) []T {
	var out []T
	for _, id := range slices.SortedFunc(maps.Keys(m), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		if match(m[id]) {
			out = append(out, m[id])
		}
	}
	return out
}

// page is up to limit of ids behind after, each once, zero ones left out.
func page(ids []uuid.UUID, after uuid.UUID, limit int) []uuid.UUID {
	slices.SortFunc(ids, uuid.UUID.Compare)
	ids = slices.Compact(ids)
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	return ids[:min(limit, len(ids))]
}
