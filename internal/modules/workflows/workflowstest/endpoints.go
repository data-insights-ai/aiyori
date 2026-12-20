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
func (s *Store) Confirm(_ context.Context, workflowID uuid.UUID, version int, by uuid.UUID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := confirmation{workflowID: workflowID, version: version, by: by}
	if !slices.Contains(s.confirmations, c) {
		s.confirmations = append(s.confirmations, c)
	}
	s.dropUnconfirmed(func(c confirmation) bool { return c.workflowID == workflowID && c.version == version }, true)
	for i, r := range s.runs {
		if r.WorkflowID != workflowID || r.Version != version || r.State != workflows.RunWaiting || !r.Deadline.After(at) {
			continue
		}
		changed := at
		if !changed.After(r.UpdatedAt) {
			changed = r.UpdatedAt.Add(time.Microsecond)
		}
		s.runs[i].State, s.runs[i].WaitUntil, s.runs[i].UpdatedAt = workflows.RunRunning, time.Time{}, changed
		s.enqueued = append(s.enqueued, r.ID)
	}
	return nil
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

// PostOf implements workflows.Store.
func (s *Store) PostOf(_ context.Context, messageID uuid.UUID) (workflows.PostedStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		for _, st := range s.steps[r.ID] {
			if st.EffectID == messageID && st.Kind == "post" {
				return workflows.PostedStep{RunID: r.ID, WorkflowID: r.WorkflowID, Version: r.Version, ChannelID: r.ChannelID, Path: st.Path}, nil
			}
		}
	}
	return workflows.PostedStep{}, workflows.ErrNotFound
}
