// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"fmt"
)

// keyHolder refuses a key or grant of an account that never holds one (a
// workflow's, ADR 0037), however it came to exist: such an account is
// acted as only by its module, through PrincipalOf without a key.
func (s *Service) keyHolder(ctx context.Context, owner User) error {
	if owner.Kind != KindService {
		return nil
	}
	keyless, err := s.store.Keyless(ctx, owner.ID)
	if err != nil {
		return fmt.Errorf("look up account: %w", err)
	}
	if keyless {
		return ErrUnauthenticated
	}
	return nil
}
