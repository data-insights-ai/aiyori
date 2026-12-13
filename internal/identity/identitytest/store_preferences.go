// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// PreferencesOf implements identity.Store.
func (s *Store) PreferencesOf(_ context.Context, userID uuid.UUID) (identity.Preferences, error) {
	defer s.lock()()
	p, ok := s.data.prefs[userID]
	return found(p, ok)
}

// UpdatePreferences implements identity.Store.
func (s *Store) UpdatePreferences(_ context.Context, userID uuid.UUID, change people.PreferencesChange, _ time.Time) (identity.Preferences, error) {
	defer s.lock()()
	p, ok := s.data.prefs[userID]
	if !ok {
		p = identity.DefaultPreferences
	}
	p = change.Apply(p)
	s.data.prefs[userID] = p
	return p, nil
}
