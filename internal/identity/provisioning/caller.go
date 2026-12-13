// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning

import (
	"context"
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Caller is the connection the request comes from: a key of a
// connection's service account with scope identity.ScopeScimWrite, or
// identity.ScopeScimRead for one that only reads. Anything else is identity.ErrForbidden, a
// request without a principal identity.ErrUnauthenticated.
func (s *Service) Caller(ctx context.Context, write bool) (identity.ProvisioningAccount, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.ProvisioningAccount{}, err
	}
	scope := identity.ScopeScimRead
	if write {
		scope = identity.ScopeScimWrite
	}
	if !p.ViaKey() || !p.Allows(scope) {
		return identity.ProvisioningAccount{}, identity.ErrForbidden
	}
	c, err := s.store.ProvisioningAccountOf(ctx, p.UserID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.ProvisioningAccount{}, identity.ErrForbidden
	}
	return c, err
}

// Synced notes that the connection of the caller made a request, and
// when failure is not "" that it was refused (a status and a detail,
// which names fields only), for the admins' view of the connection. A
// caller that is no connection is ignored.
func (s *Service) Synced(ctx context.Context, failure string) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.ViaKey() {
		return nil //nolint:nilerr // nothing to note for an unknown caller
	}
	var noted *string
	if failure != "" {
		f := identity.Truncate(failure, 500)
		noted = &f
	}
	err = s.store.RecordProvisioningSync(ctx, p.UserID, s.kernel.Now(), noted)
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		return fmt.Errorf("note the sync: %w", err)
	}
	return nil
}

// principal is the caller's principal, which Caller checked.
func principal(ctx context.Context) identity.Principal {
	p, _ := identity.PrincipalFrom(ctx)
	return p
}
