// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// What the fake keeps of workspace workflows: their labels, and their
// pauses in one channel.

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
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
		if pause, ok := s.pauses[[2]uuid.UUID{w.ID, channelID}]; ok {
			w.Enabled, w.PausedReason, w.Pauses = false, pause.Reason, []workflows.ChannelPause{pause}
		}
		out = append(out, w)
	}
	return out, nil
}

// PauseIn implements workflows.Store.
func (s *Store) PauseIn(_ context.Context, workflowID, channelID uuid.UUID, reason string, at time.Time, ev workflows.Event) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]uuid.UUID{workflowID, channelID}
	if _, ok := s.pauses[key]; ok || s.index(workflowID) < 0 {
		return false, nil
	}
	for _, since := range []time.Time{s.enabledAt[workflowID], s.resumedAt[key]} {
		if !since.IsZero() && !since.Before(at) {
			return false, nil // resumed at or after the pause's cause
		}
	}
	if s.pauses == nil {
		s.pauses = map[[2]uuid.UUID]workflows.ChannelPause{}
	}
	s.pauses[key] = workflows.ChannelPause{ChannelID: channelID, Reason: reason, PausedAt: at}
	s.events = append(s.events, ev)
	return true, nil
}

// Resume implements workflows.Store.
func (s *Store) Resume(_ context.Context, workflowID uuid.UUID, at time.Time, ev workflows.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.pauses {
		if key[0] == workflowID {
			delete(s.pauses, key)
			there := ev
			there.ChannelID = key[1]
			s.events = append(s.events, there)
		}
	}
	if s.enabledAt == nil {
		s.enabledAt = map[uuid.UUID]time.Time{}
	}
	s.enabledAt[workflowID] = at
	return nil
}

// ResumeIn implements workflows.Store.
func (s *Store) ResumeIn(_ context.Context, workflowID, channelID uuid.UUID, at time.Time, ev workflows.Event) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]uuid.UUID{workflowID, channelID}
	if _, ok := s.pauses[key]; !ok {
		return false, nil
	}
	delete(s.pauses, key)
	if s.resumedAt == nil {
		s.resumedAt = map[[2]uuid.UUID]time.Time{}
	}
	s.resumedAt[key] = at
	s.events = append(s.events, ev)
	return true, nil
}

// ResumedIn implements workflows.Store.
func (s *Store) ResumedIn(_ context.Context, workflowID, channelID uuid.UUID) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resumedAt[[2]uuid.UUID{workflowID, channelID}], nil
}

// PausedIn implements workflows.Store.
func (s *Store) PausedIn(_ context.Context, workflowID, channelID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.pauses[[2]uuid.UUID{workflowID, channelID}]
	return ok, nil
}

// Pauses implements workflows.Store.
func (s *Store) Pauses(_ context.Context, workflowIDs []uuid.UUID) (map[uuid.UUID][]workflows.ChannelPause, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uuid.UUID][]workflows.ChannelPause{}
	for _, key := range slices.SortedFunc(maps.Keys(s.pauses), func(a, b [2]uuid.UUID) int {
		pa, pb := s.pauses[a], s.pauses[b]
		return cmp.Or(a[0].Compare(b[0]), pa.PausedAt.Compare(pb.PausedAt), a[1].Compare(b[1]))
	}) {
		if slices.Contains(workflowIDs, key[0]) {
			out[key[0]] = append(out[key[0]], s.pauses[key])
		}
	}
	return out, nil
}

// LabelsChanged implements workflows.Store.
func (s *Store) LabelsChanged(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.workflows, func(w workflows.Workflow) bool { return w.Workspace() && w.Command() != "" }) {
		s.events = append(s.events, workflows.Event{Commands: true})
	}
	return nil
}

// countsFrom is when a workflow's failed runs in a row in a channel count
// from: it was last enabled, or resumed in that channel.
func (s *Store) countsFrom(workflowID, channelID uuid.UUID) time.Time {
	enabled, resumed := s.enabledAt[workflowID], s.resumedAt[[2]uuid.UUID{workflowID, channelID}]
	if resumed.After(enabled) {
		return resumed
	}
	return enabled
}

// Commanded implements workflows.Store.
func (s *Store) Commanded(_ context.Context, command string) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if w.Enabled && w.Command() == command {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// WorkspaceCommandNames implements workflows.Store.
func (s *Store) WorkspaceCommandNames(context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, w := range s.workflows {
		if name := w.Command(); w.Enabled && w.Workspace() && name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// Everywhere implements workflows.Store.
func (s *Store) Everywhere(context.Context) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if on, _ := definition.EverywhereOf(w.Definition); on && w.Enabled && w.Workspace() {
			out = append(out, w)
		}
	}
	return out, nil
}
