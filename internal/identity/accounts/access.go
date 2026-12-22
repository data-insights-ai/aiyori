// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// DisableUser takes every access away from an account at once: its
// sessions and API keys end, and its passkeys and keys stop working until
// it is enabled. The assistants a person owns are disabled with them.
// Only admins may (see checkDisable for the limits).
func (s *Service) DisableUser(ctx context.Context, userID uuid.UUID) (identity.User, error) {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return identity.User{}, err
	}
	target, err := s.checkDisable(ctx, p, userID)
	if err != nil {
		return identity.User{}, err
	}
	guard := func(ctx context.Context, tx identity.Store) error { return stillDisables(ctx, tx, p, target) }
	u, err := Disable(ctx, s.kernel, userID, guard)
	if err == nil {
		s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(userID), nil)
	}
	return u, err
}

// stillDisables checks in tx, for a person, what disabling an admin asks
// (checkDisable), with the admins locked and the role read again: they may
// have been made an admin since.
func stillDisables(ctx context.Context, tx identity.Store, p identity.Principal, target identity.User) error {
	if target.Kind != identity.KindPerson {
		return nil
	}
	if _, err := tx.LockAdmins(ctx); err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	now, err := tx.UserByID(ctx, target.ID)
	if err != nil || now.Role != identity.RoleAdmin {
		return err
	}
	if p.ViaKey() {
		return identity.ErrForbidden
	}
	if err := keepsAnAdmin(ctx, tx, p.UserID, target.ID, identity.RoleMember); err != nil {
		return err
	}
	return waysin.KeepsEmergencyAccess(ctx, tx, target.ID)
}

// EndAccess ends a disabled account's sessions and keys; it leaves the
// directory, its profile answers 404, and chat ends what it observed
// (account.disabled).
func EndAccess(ctx context.Context, tx identity.Store, id uuid.UUID, now time.Time) error {
	if err := tx.RevokeSessionsOfUser(ctx, id, now); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	u, err := tx.UserByID(ctx, id)
	if err != nil {
		return err
	}
	if _, err := identity.RevokeAPIKeys(ctx, tx, id, u.Kind, now); err != nil {
		return err
	}
	if err := tx.Emit(ctx, identity.AccountDisabledEvent(id)); err != nil {
		return err
	}
	return tx.Emit(ctx, identity.ProfileEvent(id))
}

// Disable ends the account's access and that of the accounts it owns. The
// caller records the account's own entry; the owned ones are recorded here,
// naming the owner they went with. guard, when set, runs first in the
// transaction and may refuse (keepsAnAdmin for an admin). It is a
// decision by hand, never the provider's (DisableIn): a provider's
// active true no longer enables the account.
func Disable(ctx context.Context, k identity.Kernel, userID uuid.UUID, guard func(context.Context, identity.Store) error) (identity.User, error) {
	var ended Disabled
	err := k.Store().InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if guard != nil {
			if err := guard(ctx, tx); err != nil {
				return err
			}
		}
		var err error
		if ended, err = DisableIn(ctx, tx, userID, k.Now()); err != nil {
			return err
		}
		// After the account's row, as SCIM's change locks it (waysin.Of).
		return tx.ClearDisabledByProvider(ctx, userID)
	})
	if err != nil {
		return identity.User{}, err
	}
	p, _ := identity.PrincipalFrom(ctx) // the callers checked it
	Ended(ctx, k, p, ended)
	return k.Store().UserByID(ctx, userID)
}

// Disabled is what DisableIn ended, for Ended after the commit: the
// account (first) and those it owns, and the grants of connected MCP
// tools that ended with them.
type Disabled struct {
	Accounts []uuid.UUID
	Grants   []identity.APIKey
}

// DisableIn disables the account and those it owns in tx, ends their
// access and revokes its invitations.
func DisableIn(ctx context.Context, tx identity.Store, userID uuid.UUID, now time.Time) (Disabled, error) {
	if err := tx.SetUserDisabled(ctx, userID, &now); err != nil {
		return Disabled{}, err
	}
	owned, err := tx.DisableAccountsOwnedBy(ctx, userID, now)
	if err != nil {
		return Disabled{}, fmt.Errorf("disable owned accounts: %w", err)
	}
	d := Disabled{Accounts: append([]uuid.UUID{userID}, owned...)}
	if err := tx.RevokeInvitesIssuedBy(ctx, userID, now); err != nil {
		return Disabled{}, fmt.Errorf("revoke invitations: %w", err)
	}
	for _, id := range d.Accounts {
		live, err := tx.APIKeysOfUser(ctx, id, now)
		if err != nil {
			return Disabled{}, err
		}
		d.Grants = append(d.Grants, slices.DeleteFunc(live, func(k identity.APIKey) bool { return k.ClientID == nil })...)
		if err := EndAccess(ctx, tx, id, now); err != nil {
			return Disabled{}, err
		}
	}
	return d, nil
}

// Ended records the owned accounts DisableIn disabled, naming their owner
// (the first account), and the grants that ended with them, by p, and
// tells the api that each one's access ended.
func Ended(ctx context.Context, k identity.Kernel, p identity.Principal, d Disabled) {
	for i, id := range d.Accounts {
		if i > 0 {
			k.Record(ctx, p, audit.UserDisabled, identity.UserTarget(id), map[string]string{"owner": d.Accounts[0].String()})
		}
		k.AccessEnded(ctx, id)
	}
	for _, g := range d.Grants {
		k.Record(ctx, p, audit.OAuthGrantEnded, identity.KeyTarget(g.ID),
			map[string]string{"account": g.UserID.String(), "client": *g.ClientID, "by": "account_disabled"})
	}
}

// EnableUser lets a disabled account sign in again with its passkeys; its
// old sessions and keys stay ended. Only admins may, from a browser
// session: a leaked key must not give access back.
func (s *Service) EnableUser(ctx context.Context, userID uuid.UUID) (identity.User, error) {
	p, err := s.kernel.RequireAdminSession(ctx)
	if err != nil {
		return identity.User{}, err
	}
	u, err := Enable(ctx, s.kernel, userID)
	if err == nil {
		s.kernel.Record(ctx, p, audit.UserEnabled, identity.UserTarget(userID), nil)
	}
	return u, err
}

// Enable lets an account in again, and back into the directory. The
// account is resolved first, so an erased one is not found. As Disable,
// it is a decision by hand: a provider that disabled the account before
// re-enables it no more after a later disabling by hand.
func Enable(ctx context.Context, k identity.Kernel, userID uuid.UUID) (identity.User, error) {
	if err := k.RefuseDemoAccount(ctx, userID); err != nil {
		return identity.User{}, err
	}
	if _, err := k.Store().UserByID(ctx, userID); err != nil {
		return identity.User{}, err
	}
	err := k.Store().InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if err := EnableIn(ctx, tx, userID); err != nil {
			return err
		}
		// After the account's row, as in Disable.
		return tx.ClearDisabledByProvider(ctx, userID)
	})
	if err != nil {
		return identity.User{}, err
	}
	return k.Store().UserByID(ctx, userID)
}

// EnableIn enables the account in tx and tells the directory and chat
// (account.enabled).
func EnableIn(ctx context.Context, tx identity.Store, userID uuid.UUID) error {
	if err := tx.SetUserDisabled(ctx, userID, nil); err != nil {
		return err
	}
	if err := tx.Emit(ctx, identity.AccountEnabledEvent(userID)); err != nil {
		return err
	}
	return tx.Emit(ctx, identity.ProfileEvent(userID))
}

// checkDisable keeps administration reachable and returns the target. An
// admin key may disable members, which only removes access; disabling an
// admin needs a browser session, or a leaked key could lock every admin
// out and then never be revoked (enabling and revoking need a session).
// Nobody disables their own account. Disabling an admin then runs with the
// admins locked, as a role change does (keepsAnAdmin): a caller who is no
// longer an admin is refused and an admin always remains, so admins
// disabling or demoting each other at the same moment leave one, and
// under "SSO only" an enabled emergency account with a passkey remains
// (waysin.KeepsEmergencyAccess).
func (s *Service) checkDisable(ctx context.Context, p identity.Principal, userID uuid.UUID) (identity.User, error) {
	if userID == p.UserID {
		return identity.User{}, fmt.Errorf("%w: userId: an admin cannot disable their own account", identity.ErrInvalidInput)
	}
	target, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return identity.User{}, err
	}
	if target.Role == identity.RoleAdmin && p.ViaKey() {
		return identity.User{}, identity.ErrForbidden
	}
	return target, nil
}
