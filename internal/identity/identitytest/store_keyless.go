// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"time"
	"uuid"
)

// InsertKeylessAccount implements identity.Store.
func (s *Store) InsertKeylessAccount(_ context.Context, userID uuid.UUID, _ time.Time) error {
	defer s.lock()()
	s.data.keyless[userID] = true
	return nil
}

// Keyless implements identity.Store.
func (s *Store) Keyless(_ context.Context, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	return s.data.keyless[userID], nil
}

// KeylessAmong implements serviceaccounts.Store.
func (s *Store) KeylessAmong(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range ids {
		if s.data.keyless[id] {
			out = append(out, id)
		}
	}
	return out, nil
}
