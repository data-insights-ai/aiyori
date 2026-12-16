// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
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
	s.places[accountID] = slices.DeleteFunc(s.places[accountID], func(id uuid.UUID) bool { return id == channelID })
	return nil
}

// AccountPlaces implements workflows.RunStore.
func (s *Store) AccountPlaces(_ context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.places[accountID]), nil
}

// HasAccount implements workflows.RunStore.
func (s *Store) HasAccount(_ context.Context, workflowID, accountID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(workflowID)
	return i >= 0 && s.workflows[i].AccountID == accountID, nil
}

// ClearAccount implements workflows.RunStore.
func (s *Store) ClearAccount(_ context.Context, workflowID, accountID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(workflowID); i >= 0 && s.workflows[i].AccountID == accountID {
		s.workflows[i].AccountID = uuid.UUID{}
		s.retired = append(s.retired, Retirement{AccountID: accountID, WorkflowID: workflowID})
	}
	return nil
}

// RetireAccount implements workflows.RunStore.
func (s *Store) RetireAccount(_ context.Context, accountID, workflowID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retired = append(s.retired, Retirement{AccountID: accountID, WorkflowID: workflowID})
	return nil
}
