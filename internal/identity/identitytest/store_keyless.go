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
