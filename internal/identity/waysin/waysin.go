// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package waysin holds the ways into an account that a removal must
// keep: its passkeys and sign-on links, the workspace's last admin, and
// the emergency accounts under "SSO only". Each check runs in the
// caller's transaction and takes the locks the removals queue on.
package waysin

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Of locks the account (Store.LockUser) and returns its passkeys and
// the sign-on links that still sign in (UsableSignOnLinksOfUser), in tx,
// for a removal of one of them that must keep the last: every such
// removal (passkeys.Service, signon.Service.Unlink) counts through it, so
// two at once see each other.
func Of(ctx context.Context, tx identity.Store, userID uuid.UUID) ([]identity.Passkey, []identity.SignOnLink, error) {
	if err := tx.LockUser(ctx, userID); err != nil {
		return nil, nil, fmt.Errorf("lock the account: %w", err)
	}
	passkeys, err := tx.PasskeysOfUser(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list passkeys: %w", err)
	}
	links, err := tx.UsableSignOnLinksOfUser(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list links: %w", err)
	}
	return passkeys, links, nil
}

// ErrNoEmergencyAccess refuses what would leave no enabled emergency
// account with a passkey while "SSO only" is on: a broken provider would
// then lock everyone out.
var ErrNoEmergencyAccess = fmt.Errorf("%w: ssoOnly needs an enabled emergency account with a passkey; "+
	"name an admin with a passkey one first (setEmergencyAccounts)", identity.ErrConflict)

// EmergencyAccess checks in tx, with the admins locked so none is demoted,
// disabled or loses a passkey meanwhile, that an emergency account other
// than except is an enabled admin with a passkey: before "SSO only" is
// turned on, and, while it is on, after an emergency account's passkey is
// removed or the list changes, and before one is demoted, disabled or
// erased (except).
func EmergencyAccess(ctx context.Context, tx identity.Store, except uuid.UUID) error {
	admins, err := tx.LockAdmins(ctx)
	if err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	listed, err := tx.EmergencyAccounts(ctx)
	if err != nil {
		return fmt.Errorf("list the emergency accounts: %w", err)
	}
	for _, id := range listed {
		if id == except || !slices.Contains(admins, id) {
			continue
		}
		passkeys, err := tx.PasskeysOfUser(ctx, id)
		if err != nil {
			return fmt.Errorf("list passkeys: %w", err)
		}
		if len(passkeys) > 0 {
			return nil
		}
	}
	return ErrNoEmergencyAccess
}

// KeepsEmergencyAccess is EmergencyAccess while "SSO only" is on. It locks
// the admins before it reads the rules, as changing them does, so the
// rules stay as read until tx ends.
func KeepsEmergencyAccess(ctx context.Context, tx identity.Store, except uuid.UUID) error {
	if _, err := tx.LockAdmins(ctx); err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	rules, err := tx.SignOnRules(ctx)
	if err != nil {
		return fmt.Errorf("read the sign-on rules: %w", err)
	}
	if !rules.SSOOnly {
		return nil
	}
	return EmergencyAccess(ctx, tx, except)
}

// KeepsAnotherAdmin refuses to take an enabled admin's account away (a
// disabling, an erasure) when no other admin would be left, or, under
// "SSO only", no emergency account (KeepsEmergencyAccess). It locks the
// admins.
func KeepsAnotherAdmin(ctx context.Context, tx identity.Store, u identity.User) error {
	if u.Role != identity.RoleAdmin || u.Disabled {
		return nil
	}
	admins, err := tx.LockAdmins(ctx)
	if err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	if len(slices.DeleteFunc(admins, func(id uuid.UUID) bool { return id == u.ID })) == 0 {
		return fmt.Errorf("%w: userId: the workspace keeps at least one admin; make someone else admin first", identity.ErrInvalidInput)
	}
	return KeepsEmergencyAccess(ctx, tx, u.ID)
}
