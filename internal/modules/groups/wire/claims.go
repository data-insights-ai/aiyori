// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"uuid"
)

// applier is the claims part's answer to sign-on's GroupClaims port.
type applier interface {
	ApplyClaims(ctx context.Context, providerID, userID uuid.UUID, groups []string, overage bool) error
}

// switchedClaims is the GroupClaims port that follows the module's
// switch: identity's sign-on calls it at every sign-in, outside the
// module's operations and queues, so without it a switched-off module
// would still rewrite memberships. While off, a sign-in changes no
// group; the next one after the switch is back applies the claim.
type switchedClaims struct {
	on     func() bool
	claims applier
}

// ApplyClaims implements signon.GroupClaims.
func (s switchedClaims) ApplyClaims(ctx context.Context, providerID, userID uuid.UUID, groups []string, overage bool) error {
	if !s.on() {
		return nil
	}
	return s.claims.ApplyClaims(ctx, providerID, userID, groups, overage)
}
