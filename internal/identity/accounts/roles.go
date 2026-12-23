// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// SetRole changes a person's role; only admins may, from a browser
// session signed in within identity.FreshSession, since making someone an
// admin gives access. Nobody changes
// their own role, and the change runs with the admins locked: it is
// refused when its caller is no longer an admin or no admin would remain,
// so two admins demoting each other leave one. Changing an admin's or a
// compliance account's role revokes their API keys (a key with admin or
// holds scopes would otherwise regain them should the role come back) and
// an admin's pending invitations. A guest may be made a member, which ends its term; a
// member is never made a guest (ErrConflict): a guest is invited as one,
// to channels. The person hears role.changed on their own topic. Under
// "SSO only" an emergency account is demoted only while another remains,
// and the passkeys of someone who is no longer an emergency account or a
// guest end with their sessions (emergency.Lock).
func (s *Service) SetRole(ctx context.Context, userID uuid.UUID, role identity.Role) (identity.User, error) {
	// Every change needs an admin, so every role Role.NeedsAdminToGrant names
	// is an admin's to give here; a change can also lower one.
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return identity.User{}, err
	}
	if userID == p.UserID {
		return identity.User{}, fmt.Errorf("%w: userId: an admin cannot change their own role", identity.ErrInvalidInput)
	}
	if !role.Valid() {
		return identity.User{}, fmt.Errorf("%w: role: unknown role %q", identity.ErrInvalidInput, role)
	}
	target, err := s.store.UserByID(ctx, userID)
	if err != nil || target.Role == role {
		return target, err
	}
	if target.Kind != identity.KindPerson {
		return identity.User{}, fmt.Errorf("%w: userId: only a person has a role to change", identity.ErrInvalidInput)
	}
	if role == identity.RoleGuest {
		return identity.User{}, fmt.Errorf("%w: role: a member is never made a guest; invite the person as one", identity.ErrConflict)
	}
	var ended emergency.Ended
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		target, ended, err = s.changeRole(ctx, tx, p.UserID, userID, role)
		return err
	})
	if err != nil || target.Role == role {
		return target, err
	}
	s.kernel.Record(ctx, p, audit.UserRoleChanged, identity.UserTarget(userID), map[string]string{"from": string(target.Role), "to": string(role)})
	ended.Notify(ctx, s.kernel)
	target.Role = role
	return target, nil
}

// changeRole changes the role in tx, in the lock order: the passkeys
// under "SSO only" and the admins (emergency.Lock), then the account,
// which it reads again: what ends with the former role follows the role
// it had now, not the one it had before another admin's change. It
// returns the account as it was; one that has role already stays as it is.
func (s *Service) changeRole(ctx context.Context, tx identity.Store, caller, userID uuid.UUID, role identity.Role) (identity.User, emergency.Ended, error) {
	h, err := emergency.Lock(ctx, tx)
	if err != nil {
		return identity.User{}, emergency.Ended{}, err
	}
	if err := keepsAnAdmin(ctx, tx, caller, userID, role); err != nil {
		return identity.User{}, emergency.Ended{}, err
	}
	if err := tx.LockUser(ctx, userID); err != nil {
		return identity.User{}, emergency.Ended{}, err
	}
	target, err := tx.UserByID(ctx, userID)
	if err != nil || target.Role == role {
		return target, emergency.Ended{}, err
	}
	if h.SSOOnly && target.Role == identity.RoleAdmin {
		if err := waysin.EmergencyAccess(ctx, tx, userID); err != nil {
			return identity.User{}, emergency.Ended{}, err
		}
	}
	if err := s.setRole(ctx, tx, target, role); err != nil {
		return identity.User{}, emergency.Ended{}, err
	}
	ended, err := h.End(ctx, tx, s.kernel.Now())
	return target, ended, err
}

// setRole stores the role, tells of it and ends what the former one held.
func (s *Service) setRole(ctx context.Context, tx identity.Store, target identity.User, role identity.Role) error {
	if err := tx.SetUserRole(ctx, target.ID, role); err != nil {
		return err
	}
	if err := tx.Emit(ctx, identity.RoleChangedEvent(target.ID)); err != nil {
		return err
	}
	// The directory too: the admins' list of people shows the role.
	if err := tx.Emit(ctx, identity.ProfileEvent(target.ID)); err != nil {
		return err
	}
	return s.leftRole(ctx, tx, target.ID, target.Role)
}

// keepsAnAdmin locks the admins and refuses the change unless the caller
// is one of them still and, after it, an admin remains.
func keepsAnAdmin(ctx context.Context, tx identity.Store, caller, userID uuid.UUID, role identity.Role) error {
	admins, err := tx.LockAdmins(ctx)
	if err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	if !slices.Contains(admins, caller) {
		return identity.ErrForbidden
	}
	if role != identity.RoleAdmin && len(slices.DeleteFunc(admins, func(id uuid.UUID) bool { return id == userID })) == 0 {
		return fmt.Errorf("%w: role: the workspace keeps at least one admin", identity.ErrInvalidInput)
	}
	return nil
}

// leftRole takes from the account what its former role held: a guest's
// term, a former compliance account's keys, as they could hold the holds'
// scopes, and from a former admin what needed the role: their keys, as
// they could hold admin scopes, their pending invitations and their place
// among the emergency accounts.
func (s *Service) leftRole(ctx context.Context, tx identity.Store, userID uuid.UUID, former identity.Role) error {
	switch former {
	case identity.RoleGuest:
		if err := tx.DeleteGuest(ctx, userID); err != nil {
			return fmt.Errorf("end the guest's term: %w", err)
		}
		return nil
	case identity.RoleMember:
		return nil
	case identity.RoleCompliance:
		// Its keys may hold the holds' scopes, which only this role carries.
		_, err := identity.RevokeAPIKeys(ctx, tx, userID, identity.KindPerson, s.kernel.Now())
		return err
	}
	// Only a person holds a role an admin gives.
	if _, err := identity.RevokeAPIKeys(ctx, tx, userID, identity.KindPerson, s.kernel.Now()); err != nil {
		return err
	}
	if err := tx.RevokeInvitesIssuedBy(ctx, userID, s.kernel.Now()); err != nil {
		return fmt.Errorf("revoke invitations: %w", err)
	}
	if err := tx.DeleteEmergencyAccount(ctx, userID); err != nil {
		return fmt.Errorf("leave the emergency accounts: %w", err)
	}
	return nil
}
