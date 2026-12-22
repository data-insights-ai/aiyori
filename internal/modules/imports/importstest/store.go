// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package importstest holds an in-memory imports.Store for the service's
// tests and the adapters' tests.
package importstest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

type data struct {
	runs     map[uuid.UUID]imports.Run
	problems map[uuid.UUID][]imports.Problem
	objects  map[[3]string]imports.Object
	people   map[uuid.UUID]map[string]people.Person
	given    map[[2]uuid.UUID]map[string]imports.Given
	// events are the runs import.updated named, in order; queued the runs
	// whose next step was queued.
	events, queued []uuid.UUID
	// writes counts the writes of what imports gave (PutGiven).
	writes int
}

func (d data) clone() data {
	out := d
	out.runs, out.objects, out.events, out.queued = maps.Clone(d.runs), maps.Clone(d.objects), slices.Clone(d.events), slices.Clone(d.queued)
	out.problems = make(map[uuid.UUID][]imports.Problem, len(d.problems))
	for k, v := range d.problems {
		out.problems[k] = slices.Clone(v)
	}
	out.people = make(map[uuid.UUID]map[string]people.Person, len(d.people))
	for k, v := range d.people {
		out.people[k] = maps.Clone(v)
	}
	out.given = make(map[[2]uuid.UUID]map[string]imports.Given, len(d.given))
	for k, v := range d.given {
		out.given[k] = maps.Clone(v)
	}
	return out
}

// Store keeps everything in memory (moduletest.Memory): what a
// transaction told and queued counts only when it commits.
type Store struct {
	m *moduletest.Memory[data]
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{
		runs: map[uuid.UUID]imports.Run{}, problems: map[uuid.UUID][]imports.Problem{}, objects: map[[3]string]imports.Object{},
		people: map[uuid.UUID]map[string]people.Person{}, given: map[[2]uuid.UUID]map[string]imports.Given{},
	}, data.clone)}
}

var _ imports.Store = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// Events are the runs import.updated named so far, in order.
func (s *Store) Events() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// Writes counts the writes of what imports gave (PutGiven) so far.
func (s *Store) Writes() int {
	defer s.lock()()
	return s.data().writes
}

// TakeQueued returns the runs queued and forgets them.
func (s *Store) TakeQueued() []uuid.UUID {
	defer s.lock()()
	q := s.data().queued
	s.data().queued = nil
	return q
}

// InTx implements imports.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, imports.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m}) })
}

// errNoRun is the fake's answer to a row of a run that is not there,
// which the foreign keys refuse.
var errNoRun = errors.New("importstest: no such run")

// InsertRun implements imports.Store: a new run keeps what the table
// takes at its start; the rest only a save writes.
func (s *Store) InsertRun(_ context.Context, r imports.Run) error {
	defer s.lock()()
	if _, ok := s.data().runs[r.ID]; ok {
		return imports.ErrConflict
	}
	for _, other := range s.data().runs {
		if holdsArchive(other) && holdsArchive(r) {
			return imports.ErrConflict // as runs_one_archive
		}
	}
	s.data().runs[r.ID] = imports.Run{
		ID: r.ID, State: r.State, Failure: r.Failure, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, CreatedBy: r.CreatedBy,
		ArchiveSize: r.ArchiveSize, Archived: r.Archived,
	}
	return nil
}

// Run implements imports.Store.
func (s *Store) Run(_ context.Context, id uuid.UUID) (imports.Run, error) {
	defer s.lock()()
	r, ok := s.data().runs[id]
	if !ok {
		return imports.Run{}, imports.ErrNotFound
	}
	return r, nil
}

// RunForUpdate implements imports.Store.
func (s *Store) RunForUpdate(ctx context.Context, id uuid.UUID) (imports.Run, error) {
	return s.Run(ctx, id)
}

// Runs implements imports.Store.
func (s *Store) Runs(_ context.Context, before uuid.UUID, limit int) ([]imports.Run, error) {
	defer s.lock()()
	var out []imports.Run
	for _, r := range s.data().runs {
		if r.ID.Compare(before) < 0 {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b imports.Run) int { return b.ID.Compare(a.ID) })
	return out[:min(len(out), limit)], nil
}

// SaveRun implements imports.Store: the problems are AddProblems'.
func (s *Store) SaveRun(_ context.Context, r imports.Run) error {
	defer s.lock()()
	old, ok := s.data().runs[r.ID]
	if !ok {
		return imports.ErrNotFound
	}
	r.CreatedAt, r.Problems = old.CreatedAt, nil
	s.data().runs[r.ID] = r
	return nil
}

// DeleteRun implements imports.Store: its problems and people go with
// it, its objects stay.
func (s *Store) DeleteRun(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data().runs[id]; !ok {
		return imports.ErrNotFound
	}
	delete(s.data().runs, id)
	delete(s.data().problems, id)
	delete(s.data().people, id)
	return nil
}

// Uploading implements imports.Store.
func (s *Store) Uploading(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	r, ok := s.data().runs[id]
	if !ok || r.State != imports.StateUploading {
		return imports.ErrNotFound
	}
	r.UpdatedAt = at
	s.data().runs[id] = r
	return nil
}

// AddProblems implements imports.Store.
func (s *Store) AddProblems(_ context.Context, runID uuid.UUID, ps []imports.Problem) (int, error) {
	defer s.lock()()
	if _, ok := s.data().runs[runID]; !ok && len(ps) > 0 {
		return 0, errNoRun
	}
	added := 0
	for _, p := range ps {
		if !slices.Contains(s.data().problems[runID], p) {
			s.data().problems[runID] = append(s.data().problems[runID], p)
			added++
		}
	}
	return added, nil
}

// Problems implements imports.Store.
func (s *Store) Problems(_ context.Context, runID uuid.UUID, limit int) ([]imports.Problem, error) {
	defer s.lock()()
	out := slices.Clone(s.data().problems[runID])
	slices.SortFunc(out, func(a, b imports.Problem) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.Name, b.Name))
	})
	return out[:min(len(out), limit)], nil
}

// Objects implements imports.Store.
func (s *Store) Objects(_ context.Context, namespace, kind string, keys []string) (map[string]uuid.UUID, error) {
	defer s.lock()()
	out := map[string]uuid.UUID{}
	for _, k := range keys {
		if o, ok := s.data().objects[[3]string{namespace, kind, k}]; ok {
			out[k] = o.TargetID
		}
	}
	return out, nil
}

// PutObject implements imports.Store.
func (s *Store) PutObject(_ context.Context, o imports.Object) error {
	defer s.lock()()
	key := [3]string{o.Namespace, o.Kind, o.Key}
	if _, ok := s.data().objects[key]; !ok {
		s.data().objects[key] = o
	}
	return nil
}

// Targets implements imports.Store.
func (s *Store) Targets(_ context.Context, namespace string, kinds []string) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, o := range s.data().objects {
		if o.Namespace == namespace && slices.Contains(kinds, o.Kind) {
			out = append(out, o.TargetID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// ObjectsOf implements imports.Store: by namespace, kind and key.
func (s *Store) ObjectsOf(_ context.Context, targetID uuid.UUID) ([]imports.Object, error) {
	defer s.lock()()
	var out []imports.Object
	for _, o := range s.data().objects {
		if o.TargetID == targetID {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b imports.Object) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Kind, b.Kind), strings.Compare(a.Key, b.Key))
	})
	return out, nil
}

// ForgetTarget implements imports.Store.
func (s *Store) ForgetTarget(_ context.Context, targetID uuid.UUID) error {
	defer s.lock()()
	d := s.data()
	for k := range d.given {
		if k[1] == targetID {
			delete(d.given, k)
		}
	}
	for k, o := range d.objects {
		if o.TargetID == targetID {
			delete(d.objects, k)
		}
	}
	for _, rows := range d.people {
		for name, p := range rows {
			if p.AccountID == targetID {
				delete(rows, name)
			} else if p.Match != nil && p.Match.AccountID == targetID {
				p.Match = nil
				rows[name] = p
			}
		}
	}
	return nil
}

// ForgetCreator implements imports.Store.
func (s *Store) ForgetCreator(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	for id, r := range s.data().runs {
		if r.CreatedBy != nil && *r.CreatedBy == userID {
			r.CreatedBy = nil
			s.data().runs[id] = r
		}
	}
	return nil
}

// ArchivesBefore implements imports.Store: the oldest change first, at
// most 100.
func (s *Store) ArchivesBefore(_ context.Context, t time.Time) ([]imports.Run, error) {
	defer s.lock()()
	var out []imports.Run
	for _, r := range s.data().runs {
		if holdsArchive(r) && r.State != imports.StateDone && r.UpdatedAt.Before(t) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b imports.Run) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	return out[:min(len(out), 100)], nil
}

// Updated implements imports.Store: in a transaction only.
func (s *Store) Updated(_ context.Context, runID uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, runID)
	return nil
}

// Enqueue implements imports.Store: in a transaction only, as River's
// InsertTx.
func (s *Store) Enqueue(_ context.Context, runID uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().queued = append(s.data().queued, runID)
	return nil
}

// SourceKeys lists the source keys of every object recorded, for tests.
func (s *Store) SourceKeys() []string {
	defer s.lock()()
	out := make([]string, 0, len(s.data().objects))
	for k := range s.data().objects {
		out = append(out, k[2])
	}
	return out
}

// holdsArchive is the predicate of runs_one_archive.
func holdsArchive(r imports.Run) bool { return r.Archived || r.State == imports.StateUploading }

// ForgetObjects drops the records of a kind, as a step that stopped
// before it recorded them; for tests.
func (s *Store) ForgetObjects(kind string) {
	defer s.lock()()
	for k := range s.data().objects {
		if k[1] == kind {
			delete(s.data().objects, k)
		}
	}
}

// RunObjects implements imports.Store.
func (s *Store) RunObjects(_ context.Context, namespace, kind string, runID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, o := range s.data().objects {
		if o.Namespace == namespace && o.Kind == kind && o.RunID == runID {
			out = append(out, o.TargetID)
		}
	}
	return out, nil
}
