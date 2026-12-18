// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// What the fake keeps of workspace workflows: their labels, and their
// pauses in one channel.

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Labeled implements workflows.Store.
func (s *Store) Labeled(_ context.Context, labelIDs []uuid.UUID, channelID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if !w.Workspace() || !slices.Contains(labelIDs, w.LabelID) {
			continue
		}
		w = clone(w)
		if reason, ok := s.pauses[[2]uuid.UUID{w.ID, channelID}]; ok {
			w.Enabled, w.PausedReason = false, reason
		}
		out = append(out, w)
	}
	return out, nil
}

// PauseIn implements workflows.Store.
func (s *Store) PauseIn(_ context.Context, workflowID, channelID uuid.UUID, reason string, _ time.Time, ev workflows.Event) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]uuid.UUID{workflowID, channelID}
	if _, ok := s.pauses[key]; ok || s.index(workflowID) < 0 {
		return false, nil
	}
	if s.pauses == nil {
		s.pauses = map[[2]uuid.UUID]string{}
	}
	s.pauses[key] = reason
	s.events = append(s.events, ev)
	return true, nil
}

// Resume implements workflows.Store.
func (s *Store) Resume(_ context.Context, workflowID uuid.UUID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.pauses {
		if key[0] == workflowID {
			delete(s.pauses, key)
			s.events = append(s.events, workflows.Event{ChannelID: key[1], WorkflowID: workflowID})
		}
	}
	if s.enabledAt == nil {
		s.enabledAt = map[uuid.UUID]time.Time{}
	}
	s.enabledAt[workflowID] = at
	return nil
}

// PausedIn implements workflows.Store.
func (s *Store) PausedIn(_ context.Context, workflowID, channelID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.pauses[[2]uuid.UUID{workflowID, channelID}]
	return ok, nil
}

// PausedChannels implements workflows.Store.
func (s *Store) PausedChannels(_ context.Context, workflowIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uuid.UUID]int{}
	for key := range s.pauses {
		if slices.Contains(workflowIDs, key[0]) {
			out[key[0]]++
		}
	}
	return out, nil
}
