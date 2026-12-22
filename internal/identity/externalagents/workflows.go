// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package externalagents

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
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
// service account. Each key it revokes is audited by no one, as the
// upgrade revoked it, so an admin sees why the key stopped working.
func (s *Service) AdoptForWorkflow(ctx context.Context, accountID uuid.UUID) error {
	u, err := s.store.UserByID(ctx, accountID)
	if err != nil {
		return err
	}
	if u.Kind != identity.KindService || u.Role != identity.RoleMember {
		return identity.ErrForbidden
	}
	now, revoked := s.kernel.Now(), []uuid.UUID(nil)
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if revoked, err = identity.RevokeAPIKeys(ctx, tx, u.ID, u.Kind, now); err != nil {
			return err
		}
		if err := tx.InsertKeylessAccount(ctx, u.ID, now); err != nil {
			return fmt.Errorf("make the account keyless: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range revoked {
		s.kernel.Record(ctx, identity.Principal{}, audit.APIKeyRevoked, identity.KeyTarget(id),
			map[string]string{"owner": u.ID.String(), "reason": "adoptedForWorkflow"})
	}
	if len(revoked) > 0 {
		s.kernel.KeyRevoked(ctx, u.ID)
	}
	return nil
}
