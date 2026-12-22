// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// admitted runs the checks of an invitation in tx, in the lock order:
// who invites (issuerAllows, stillIssues), the address's account (invitable), and
// under "SSO only" that it is a guest's, the operator's or an admin's
// recovery of a member (ssoOnlyLimits). It returns the account it
// recovers.
func (s *Service) admitted(ctx context.Context, tx Store, invite *identity.Invite, from issuer) (*identity.User, error) {
	ssoOnly, err := issuerAllows(ctx, tx, *invite, from)
	if err != nil {
		return nil, err
	}
	// A member hears SSO only's refusal before anything about the
	// address, so the answer does not tell whether it has an account.
	if ssoOnly && !from.admin {
		return nil, errSSOOnly
	}
	if err := stillIssues(ctx, tx, *invite, from); err != nil {
		return nil, err
	}
	recovered, err := s.invitable(ctx, tx, invite, from)
	if err != nil {
		return nil, err
	}
	if ssoOnly && (recovered == nil || recovered.Role != identity.RoleMember) {
		return nil, errSSOOnly
	}
	return recovered, nil
}

// issuerAllows: the rules that depend on who invites, in the lock order,
// and whether "SSO only" limits the invitation (ssoOnlyLimits).
func issuerAllows(ctx context.Context, tx Store, invite identity.Invite, from issuer) (bool, error) {
	if err := firstAdminAllows(ctx, tx, from); err != nil {
		return false, err
	}
	return ssoOnlyLimits(ctx, tx, invite, from)
}

// stillIssues locks the account that invites until tx ends and checks
// that it may still (IssuerAllows): a demotion or a disabling revokes the
// invitations it finds, so one stored behind it would be good again once
// the rights return.
func stillIssues(ctx context.Context, tx Store, invite identity.Invite, from issuer) error {
	if from.by == nil {
		return nil
	}
	err := tx.LockUser(ctx, *from.by)
	if err == nil {
		err = IssuerAllows(ctx, tx, invite, from.admin)
	}
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrInviteInvalid) {
		return identity.ErrForbidden
	}
	return err
}

// firstAdminAllows refuses the first admin's invitation once the
// workspace has an admin; the admins stay locked until the invitation is
// in.
func firstAdminAllows(ctx context.Context, tx Store, from issuer) error {
	if !from.firstAdmin {
		return nil
	}
	admins, err := tx.LockAdmins(ctx)
	if err != nil {
		return err
	}
	if len(admins) > 0 {
		return ErrHasAdmin
	}
	return nil
}

// ssoOnlyLimits reports whether "SSO only" limits the invitation: it is
// on, and the invitation is neither a guest's nor the operator's (aiyori
// invite). Such an invitation goes in only as an admin's recovery of a
// member (issueInvite), the way back in of a member whose passkeys "SSO
// only" deleted: mailed to the confirmed address and never shown to the
// admin (recoverable), and accepted only through a provider, since a
// passkey registration refuses a member (emergency.PasskeysAllowed). The
// acceptance links the provider's account and adds no passkey. It shares
// the rules, the lock order's first step, before the invitation goes in:
// turning "SSO only" on waits until this commits and then revokes it, or
// this waits for it and reads it on.
func ssoOnlyLimits(ctx context.Context, tx Store, invite identity.Invite, from issuer) (bool, error) {
	if from.by == nil || invite.Role == identity.RoleGuest {
		return false, nil
	}
	rules, err := tx.ShareSignOnRules(ctx)
	if err != nil {
		return false, fmt.Errorf("read the sign-on rules: %w", err)
	}
	return rules.SSOOnly, nil
}
