// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// confirmation is who confirmed which version of a workflow.
type confirmation struct {
	workflowID uuid.UUID
	version    int
	by         uuid.UUID
}

// Confirm implements workflows.Store.
func (s *Store) Confirm(_ context.Context, c workflows.Confirmation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(c.WorkflowID)
	switch {
	case i < 0:
		return workflows.ErrNotFound
	case s.workflows[i].Version != c.Version:
		return workflows.ErrStale
	case c.Asked && !s.askedOnlyFor(c):
		return workflows.ErrUnseen
	}
	yes := confirmation{workflowID: c.WorkflowID, version: c.Version, by: c.By}
	if !slices.Contains(s.confirmations, yes) {
		s.confirmations = append(s.confirmations, yes)
	}
	s.dropUnconfirmed(func(o confirmation) bool { return o.workflowID == c.WorkflowID && o.version <= c.Version }, true)
	s.wakeVersions(c.WorkflowID, func(v int) bool { return v == c.Version }, c.At)
	return nil
}

// askedOnlyFor is postgres' AskedOnlyFor; the caller holds the lock.
func (s *Store) askedOnlyFor(c workflows.Confirmation) bool {
	asked := slices.Contains(s.confirmations, confirmation{workflowID: c.WorkflowID, version: c.Version, by: c.By})
	for _, u := range s.unconfirmed {
		if u.WorkflowID != c.WorkflowID {
			continue
		}
		if u.Version < c.Version {
			return false
		}
		asked = asked || u.Version == c.Version && u.PersonID == c.By
	}
	return asked
}

// wakeVersions wakes the waiting runs of a workflow's versions of names.
func (s *Store) wakeVersions(workflowID uuid.UUID, of func(version int) bool, at time.Time) {
	for i, r := range s.runs {
		if r.WorkflowID != workflowID || !of(r.Version) || r.State != workflows.RunWaiting || !r.Deadline.After(at) {
			continue
		}
		changed := at
		if !changed.After(r.UpdatedAt) {
			changed = r.UpdatedAt.Add(time.Microsecond)
		}
		s.runs[i].State, s.runs[i].WaitUntil, s.runs[i].UpdatedAt = workflows.RunRunning, time.Time{}, changed
		s.enqueued = append(s.enqueued, r.ID)
	}
}

// supersede ends what w's other versions' calls waited for, as postgres;
// the caller holds the lock.
func (s *Store) supersede(w workflows.Workflow) {
	of := func(v int) bool { return v != w.Version }
	for _, u := range s.unconfirmed {
		if u.WorkflowID == w.ID && of(u.Version) {
			s.Told = append(s.Told, u.PersonID)
		}
	}
	s.wakeVersions(w.ID, of, w.UpdatedAt)
}

// ConfirmedBy implements workflows.Store.
func (s *Store) ConfirmedBy(_ context.Context, workflowID uuid.UUID, version int) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []uuid.UUID{}
	for _, c := range s.confirmations {
		if c.workflowID == workflowID && c.version == version {
			out = append(out, c.by)
		}
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return out, nil
}

// unconfirm takes what userID confirmed or enabled or waits for, or what
// workflowID holds; the caller holds the lock.
func (s *Store) unconfirm(drop func(confirmation) bool) {
	s.confirmations = slices.DeleteFunc(s.confirmations, drop)
	s.enablers = slices.DeleteFunc(s.enablers, drop)
	s.dropUnconfirmed(drop, false)
}

// setEnabler records who wrote or enabled a version, the latest; the
// caller holds the lock and calls it only once the save holds.
func (s *Store) setEnabler(workflowID uuid.UUID, version int, by uuid.UUID) {
	if by == (uuid.UUID{}) {
		return
	}
	s.enablers = slices.DeleteFunc(s.enablers, func(c confirmation) bool { return c.workflowID == workflowID && c.version == version })
	s.enablers = append(s.enablers, confirmation{workflowID: workflowID, version: version, by: by})
}

// EnablerOf implements workflows.Store.
func (s *Store) EnablerOf(_ context.Context, workflowID uuid.UUID, version int) (uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.enablers {
		if c.workflowID == workflowID && c.version == version {
			return c.by, nil
		}
	}
	return uuid.UUID{}, workflows.ErrNotFound
}

// RunHeads implements workflows.RunStore.
func (s *Store) RunHeads(_ context.Context, ids []uuid.UUID) ([]workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Run
	for _, r := range s.runs {
		if slices.Contains(ids, r.ID) {
			out = append(out, workflows.Run{ID: r.ID, WorkflowID: r.WorkflowID, Version: r.Version, ChannelID: r.ChannelID, CreatedAt: r.CreatedAt})
		}
	}
	return out, nil
}

// StepOf implements workflows.RunStore.
func (s *Store) StepOf(_ context.Context, effectID uuid.UUID) (workflows.PostedStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		for _, st := range s.steps[r.ID] {
			if st.EffectID == effectID {
				return workflows.PostedStep{
					RunID: r.ID, WorkflowID: r.WorkflowID, Version: r.Version, ChannelID: r.ChannelID, Depth: r.Depth, Path: st.Path, Kind: st.Kind,
				}, nil
			}
		}
	}
	return workflows.PostedStep{}, workflows.ErrNotFound
}
