// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package externalagents

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// AdoptForWorkflow makes the service account of an integration the
// upgrade copied into a workflow that workflow's (docs/explanation/workflows.md, "Who it acts
// for"): keyless from now on, so a key or grant an admin issued it
// authenticates nothing, and each of them revoked as the release before
// honors it (revoked_at), so a rollback lets in no one this release
// shut out. It may run again: a keyless account stays keyless, and a
// revoked key stays revoked. Like CreateWorkflowAccount it trusts the
// module to have checked the caller; it refuses anything but a member
// service account.
func (s *Service) AdoptForWorkflow(ctx context.Context, accountID uuid.UUID) error {
	u, err := s.store.UserByID(ctx, accountID)
	if err != nil {
		return err
	}
	if u.Kind != identity.KindService || u.Role != identity.RoleMember {
		return identity.ErrForbidden
	}
	now := s.kernel.Now()
	return s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if err := identity.RevokeAPIKeys(ctx, tx, u.ID, u.Kind, now); err != nil {
			return err
		}
		if err := tx.InsertKeylessAccount(ctx, u.ID, now); err != nil {
			return fmt.Errorf("make the account keyless: %w", err)
		}
		return nil
	})
}
