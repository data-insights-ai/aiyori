// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// heldRun reports whether a legal hold in h keeps r, as the database's
// workflows.run_held: its channel is held, a custodian started it, owns
// it or is named in its data, or a person's own workflow's run acted in
// a held channel. The caller holds s.mu.
func (s *Store) heldRun(r workflows.Run, h records.HeldScope) bool {
	custodian := func(id uuid.UUID) bool { return id != (uuid.UUID{}) && slices.Contains(h.Custodians, id) }
	if slices.Contains(h.Channels, r.ChannelID) || custodian(r.StartedBy) || custodian(r.PersonID) {
		return true
	}
	for _, v := range r.Data {
		if slices.ContainsFunc(h.Custodians, func(c uuid.UUID) bool { return c.String() == v }) {
			return true
		}
	}
	return s.actedInHeld(r, h.Channels)
}

// actedInHeld reports whether r is a run of a person's own workflow that
// acted in a held channel: one its version names as a place, or one its
// data holds.
func (s *Store) actedInHeld(r workflows.Run, held []uuid.UUID) bool {
	if r.PersonID == (uuid.UUID{}) {
		return false
	}
	named := func(v string) bool {
		return slices.ContainsFunc(held, func(c uuid.UUID) bool { return c.String() == v })
	}
	for _, v := range r.Data {
		if named(v) {
			return true
		}
	}
	for _, v := range s.versions[r.WorkflowID] {
		var def any
		if v.Number == r.Version && json.Unmarshal(v.Definition, &def) == nil && slices.ContainsFunc(placesIn(def), named) {
			return true
		}
	}
	return false
}

// placesIn are the values of every "place" field anywhere in a decoded
// definition.
func placesIn(v any) []string {
	var out []string
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if p, ok := x.(string); ok && k == "place" {
				out = append(out, p)
			}
			out = append(out, placesIn(x)...)
		}
	case []any:
		for _, x := range t {
			out = append(out, placesIn(x)...)
		}
	}
	return out
}

// holdsOf reads the holds as the database store does, refusing without
// them.
func holdsOf(ctx context.Context, held workflows.Holds) (records.HeldScope, error) {
	if held == nil {
		return records.HeldScope{}, workflows.ErrNoHolds
	}
	return held(ctx)
}

// remove takes the workflow at i out of the store: its runs no hold in h
// keeps go, and so does it, or into deleted with the runs a hold keeps,
// which end as canceled if open.
// The caller holds s.mu.
func (s *Store) remove(i int, h records.HeldScope) workflows.Workflow {
	w := s.workflows[i]
	s.bury(w.ID)
	s.workflows = slices.Delete(s.workflows, i, i+1)
	s.unconfirm(func(c confirmation) bool { return c.workflowID == w.ID })
	s.runs = slices.DeleteFunc(s.runs, func(r workflows.Run) bool { return r.WorkflowID == w.ID && !s.heldRun(r, h) })
	if slices.ContainsFunc(s.runs, func(r workflows.Run) bool { return r.WorkflowID == w.ID }) {
		if s.deleted == nil {
			s.deleted = map[uuid.UUID]workflows.Workflow{}
		}
		s.deleted[w.ID] = w
		now := time.Now()
		for i, r := range s.runs {
			if r.WorkflowID == w.ID && !r.State.Ended() {
				r.State, r.WaitUntil, r.UpdatedAt, r.EndedAt = workflows.RunCanceled, time.Time{}, now, now
				s.runs[i] = r
			}
		}
		return w
	}
	delete(s.versions, w.ID)
	return w
}

// PurgeDeleted implements workflows.RunStore.
func (s *Store) PurgeDeleted(ctx context.Context, held workflows.Holds, after uuid.UUID, limit int) (int, uuid.UUID, error) {
	h, err := holdsOf(ctx, held)
	if err != nil {
		return 0, uuid.UUID{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := slices.SortedFunc(maps.Keys(s.deleted), func(a, b uuid.UUID) int { return a.Compare(b) })
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	var next uuid.UUID
	if len(ids) >= limit {
		ids, next = ids[:limit], ids[limit-1]
	}
	n := 0
	for _, id := range ids {
		s.runs = slices.DeleteFunc(s.runs, func(r workflows.Run) bool { return r.WorkflowID == id && !s.heldRun(r, h) })
		if !slices.ContainsFunc(s.runs, func(r workflows.Run) bool { return r.WorkflowID == id }) {
			delete(s.deleted, id)
			delete(s.versions, id)
			n++
		}
	}
	return n, next, nil
}

// Deleted reports whether the store keeps the workflow as deleted, for
// the runs a hold keeps; for tests.
func (s *Store) Deleted(id uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.deleted[id]
	return ok
}

// NoHolds are the holds of a workspace without any; for tests.
func NoHolds(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil }

// unnameRuns takes the person out of the runs that name them, but those
// a hold in h keeps. The caller holds s.mu.
func (s *Store) unnameRuns(userID uuid.UUID, at time.Time, h records.HeldScope) {
	for i, r := range s.runs {
		if !r.NamesPerson(userID) || s.heldRun(r, h) {
			continue
		}
		r.Data = r.Unnamed(userID)
		if r.StartedBy == userID {
			r.StartedBy = uuid.UUID{}
		}
		r.UpdatedAt = at
		s.runs[i] = r
	}
}

// anyWorkflow is the workflow by id, also one deleted while a hold
// keeps its runs; zero when gone. The caller holds s.mu.
func (s *Store) anyWorkflow(id uuid.UUID) workflows.Workflow {
	if i := s.index(id); i >= 0 {
		return clone(s.workflows[i])
	}
	return s.deleted[id]
}

// ErasePerson implements workflows.Store.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds) (paused, deleted []workflows.Workflow, err error) {
	h, err := holdsOf(ctx, held)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted = append(s.deleteOwn(userID, h), s.eraseDrafts(userID)...)
	s.asks = slices.DeleteFunc(s.asks, func(row askRow) bool { return row.person == userID })
	s.unconfirm(func(c confirmation) bool { return c.by == userID })
	s.unnameLimits(userID)
	s.unnameRuns(userID, at, h)
	for i, w := range s.workflows {
		if w.OwnerID != userID {
			continue
		}
		was := w.Enabled
		w.OwnerID, w.Enabled, w.UpdatedAt = uuid.UUID{}, false, at
		if was {
			w.PausedReason = workflows.ErrorOwnerLost
		}
		s.workflows[i] = w
		s.events = append(s.events, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID, Commands: workflows.HasCommand(w)})
		if was {
			paused = append(paused, clone(w))
		}
	}
	for id, vs := range s.versions {
		for i := range vs {
			if vs[i].CreatedBy == userID {
				s.versions[id][i].CreatedBy = uuid.UUID{}
			}
		}
	}
	return paused, deleted, nil
}

// deleteOwn deletes a person's own workflows with their versions and
// the runs no hold in h keeps, under s.mu, and returns them.
func (s *Store) deleteOwn(userID uuid.UUID, h records.HeldScope) []workflows.Workflow {
	var out []workflows.Workflow
	for i, w := range slices.Backward(s.workflows) {
		if w.Personal() && w.OwnerID == userID {
			out = append(out, clone(s.remove(i, h)))
		}
	}
	slices.Reverse(out)
	return out
}
