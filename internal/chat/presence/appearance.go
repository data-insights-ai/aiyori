// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"fmt"
	"slices"
	"uuid"
)

// WithAppearance lets people appear offline; without it everyone's
// presence shows as it is.
func WithAppearance(a Appearance) Option { return func(s *Service) { s.appearance = a } }

// AppearanceChanged tells whoever watches userID that their presence
// changed: they started or stopped appearing offline. notify calls it
// through internal/app when the setting changes.
func (s *Service) AppearanceChanged(userID uuid.UUID) { s.changed.add(userID) }

// appearingOffline returns those of ids who appear offline.
func (s *Service) appearingOffline(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if s.appearance == nil || len(ids) == 0 {
		return nil, nil
	}
	hidden, err := s.appearance.AppearingOffline(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read who appears offline: %w", err)
	}
	return hidden, nil
}

// tellPresence queues the states of ids whose presence changed, but of
// nobody who appears offline: a batch sent as they connect would tell
// their watchers when they did, though it shows them offline. When that
// cannot be read it queues all of them, since their states show them
// offline anyway, and a lost change would leave a watcher with an old
// state.
func (s *Service) tellPresence(ctx context.Context, ids ...uuid.UUID) error {
	hidden, err := s.appearingOffline(ctx, ids)
	if err != nil {
		s.changed.add(ids...)
		return err
	}
	s.changed.add(slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return slices.Contains(hidden, id) })...)
	return nil
}
