// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// Sidebar implements chat.Store.
func (s *Store) Sidebar(_ context.Context, userID uuid.UUID) (sidebar.Sidebar, error) {
	defer s.lock()()
	sb, ok := s.data.sidebars[userID]
	if !ok {
		return sidebar.Sidebar{}, chat.ErrNotFound
	}
	return sb, nil
}

// SetSidebar implements chat.Store.
func (s *Store) SetSidebar(_ context.Context, sb sidebar.Sidebar, was *time.Time) (bool, error) {
	defer s.lock()()
	old, ok := s.data.sidebars[sb.UserID]
	if ok != (was != nil) || ok && !old.UpdatedAt.Equal(*was) {
		return false, nil
	}
	s.data.sidebars[sb.UserID] = sb
	return true, nil
}

// MemberChannelsAmong implements chat.Store.
func (s *Store) MemberChannelsAmong(_ context.Context, userID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	out := []uuid.UUID{}
	for _, id := range ids {
		if _, ok := s.data.members[[2]uuid.UUID{id, userID}]; ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}
