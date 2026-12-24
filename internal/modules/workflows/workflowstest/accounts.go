// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// SetAccount implements workflows.RunStore.
func (s *Store) SetAccount(_ context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(workflowID)
	if i < 0 {
		return uuid.UUID{}, workflows.ErrNotFound
	}
	if s.workflows[i].AccountID == (uuid.UUID{}) {
		s.workflows[i].AccountID = accountID
	}
	return s.workflows[i].AccountID, nil
}

// JoinPlace implements workflows.RunStore.
func (s *Store) JoinPlace(_ context.Context, workflowID, accountID, channelID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(workflowID); i < 0 || s.workflows[i].AccountID != accountID {
		return workflows.ErrNotFound
	}
	if s.places == nil {
		s.places = map[uuid.UUID][]uuid.UUID{}
	}
	if !slices.Contains(s.places[accountID], channelID) {
		s.places[accountID] = append(s.places[accountID], channelID)
	}
	return nil
}

// LeavePlace implements workflows.RunStore.
func (s *Store) LeavePlace(_ context.Context, accountID, channelID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.places != nil {
		s.places[accountID] = slices.DeleteFunc(s.places[accountID], func(id uuid.UUID) bool { return id == channelID })
	}
	return nil
}

// InPlace implements workflows.RunStore.
func (s *Store) InPlace(ctx context.Context, _, _ uuid.UUID, fn func(context.Context) error) error {
	s.inPlace.Lock()
	defer s.inPlace.Unlock()
	s.mu.Lock()
	s.placeLocks++
	s.mu.Unlock()
	return fn(ctx)
}

// PlaceLocks counts the times InPlace took a place's lock.
func (s *Store) PlaceLocks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.placeLocks
}

// AccountPlaces implements workflows.RunStore.
func (s *Store) AccountPlaces(_ context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.places[accountID]), nil
}

// JoinedIn implements workflows.RunStore.
func (s *Store) JoinedIn(_ context.Context, channelID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if w.Workspace() && slices.Contains(s.places[w.AccountID], channelID) {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// OpenRunsIn implements workflows.RunStore.
func (s *Store) OpenRunsIn(_ context.Context, workflowID, channelID uuid.UUID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.runs {
		if r.WorkflowID == workflowID && r.ChannelID == channelID && !r.State.Ended() {
			n++
		}
	}
	return n, nil
}

// HasAccount implements workflows.RunStore.
func (s *Store) HasAccount(_ context.Context, workflowID, accountID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(workflowID)
	return i >= 0 && s.workflows[i].AccountID == accountID, nil
}

// RetireAccount implements workflows.RunStore.
func (s *Store) RetireAccount(_ context.Context, accountID, workflowID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retired = append(s.retired, Retirement{AccountID: accountID, WorkflowID: workflowID})
	return nil
}

// InTx implements workflows.Store: a failed fn leaves the workflows and
// drafts as they were.
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	s.mu.Lock()
	kept, versions, events, enablers := slices.Clone(s.workflows), maps.Clone(s.versions), slices.Clone(s.events), slices.Clone(s.enablers)
	drafts := slices.Clone(s.drafts)
	s.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		s.mu.Lock()
		s.workflows, s.versions, s.events, s.enablers = kept, versions, events, enablers
		s.drafts = drafts
		s.mu.Unlock()
	}
	return err
}
