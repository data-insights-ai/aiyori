// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"slices"
	"uuid"
)

// dropDisabledAccount takes from a workflow being enabled again an
// account identity disabled, so its next step makes a new one: one
// retired while its storing was still under way, or disabled by an admin
// (which paused the workflow).
func (s *Service) dropDisabledAccount(ctx context.Context, w Workflow) error {
	if w.AccountID == (uuid.UUID{}) {
		return nil
	}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{w.AccountID})
	if err != nil || slices.Contains(active, w.AccountID) {
		return err
	}
	return s.p.Store.ClearAccount(ctx, w.ID, w.AccountID)
}
