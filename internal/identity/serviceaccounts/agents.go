// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// RenameServiceAccount renames an external agent (ADR 0040, updateAgent),
// from a browser session, as whoever manages its keys: an admin any, a
// person their own. A workflow's account is named by its workflow and a
// provisioning connection's by its connection, so neither is renamed
// here. Everyone hears ProfileUpdated, so names refresh.
func (s *Service) RenameServiceAccount(ctx context.Context, id uuid.UUID, displayName string) (identity.User, error) {
	p, account, err := s.serviceAccount(ctx, id)
	if err != nil {
		return identity.User{}, err
	}
	switch keyless, err := s.store.Keyless(ctx, id); {
	case err != nil:
		return identity.User{}, err
	case keyless:
		return identity.User{}, fmt.Errorf("%w: a workflow's account takes its workflow's name", identity.ErrForbidden)
	}
	name, err := identity.NormalizeName("displayName", displayName)
	if err != nil {
		return identity.User{}, err
	}
	if name == account.DisplayName {
		return account, nil
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.SetDisplayName(ctx, id, name); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(id))
	})
	if err != nil {
		return identity.User{}, err
	}
	s.kernel.Record(ctx, p, audit.UserProfileChanged, identity.UserTarget(id), map[string]string{"fields": "displayName"})
	account.DisplayName = name
	return account, nil
}
