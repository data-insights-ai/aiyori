// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"fmt"
	"slices"
	"uuid"
)

// AccountName is how a workflow's account is shown: as a workflow.
func AccountName(name string) string { return "Workflow: " + name }

// usableAccount refuses to enable a workflow whose account identity has
// disabled: that is an admin's decision, which a new account must not
// get around. An admin enables the account again, then the workflow.
func (s *Service) usableAccount(ctx context.Context, w Workflow) error {
	if w.AccountID == (uuid.UUID{}) {
		return nil
	}
	active, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{w.AccountID})
	if err != nil || slices.Contains(active, w.AccountID) {
		return err
	}
	return fmt.Errorf("%w: the workflow's account is disabled; an admin enables it again", ErrConflict)
}
