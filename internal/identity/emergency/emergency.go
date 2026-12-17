// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emergency

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// MaxAccounts bounds the list: one or two admins keep a way in, few
// enough that a passkey stays the exception under "SSO only".
const MaxAccounts = 2

// List returns the emergency accounts, oldest first, for admins.
func (s *Service) List(ctx context.Context) ([]uuid.UUID, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.store.EmergencyAccounts(ctx)
}

// Effect counts what turning "SSO only" on would end now, for admins, to
// show before they turn it on.
func (s *Service) Effect(ctx context.Context) (Effect, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return Effect{}, err
	}
	return s.store.SSOOnlyEffect(ctx, s.kernel.Now())
}

// Set names the emergency accounts, from an admin's browser session signed
// in within identity.FreshSession: the list decides who keeps a passkey. Each is an enabled admin with a
// passkey. Under "SSO only" the list keeps one, and whoever leaves it
// loses their passkeys and the sessions they started, as turning it on
// does (Lock, End).
func (s *Service) Set(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) > MaxAccounts || len(distinct(ids)) != len(ids) {
		return nil, fmt.Errorf("%w: userIds: at most %d different admins", identity.ErrInvalidInput, MaxAccounts)
	}
	var ended Ended
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		h, err := Lock(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.Contains(h.Admins, p.UserID) {
			return identity.ErrForbidden // demoted or disabled meanwhile
		}
		if err := named(ctx, tx, h.Admins, ids); err != nil {
			return err
		}
		if err := tx.SetEmergencyAccounts(ctx, ids, s.kernel.Now()); err != nil {
			return fmt.Errorf("store the emergency accounts: %w", err)
		}
		if h.SSOOnly {
			if err := waysin.EmergencyAccess(ctx, tx, uuid.Nil()); err != nil {
				return err
			}
		}
		ended, err = h.End(ctx, tx, s.kernel.Now())
		return err
	})
	if err != nil {
		return nil, err
	}
	details := ended.Details()
	details["userIds"] = strings.Join(mapIDs(ids), ",")
	s.kernel.Record(ctx, p, audit.SignOnEmergencyChanged, identity.WorkspaceTarget, details)
	ended.Notify(ctx, s.kernel)
	return ids, nil
}

// named refuses an id that is not an enabled admin with a passkey.
func named(ctx context.Context, tx Store, admins, ids []uuid.UUID) error {
	for _, id := range ids {
		if !slices.Contains(admins, id) {
			return fmt.Errorf("%w: userIds: %s is not an enabled admin", identity.ErrInvalidInput, id)
		}
		passkeys, err := tx.PasskeysOfUser(ctx, id)
		if err != nil {
			return fmt.Errorf("list passkeys: %w", err)
		}
		if len(passkeys) == 0 {
			return fmt.Errorf("%w: userIds: %s has no passkey", identity.ErrInvalidInput, id)
		}
	}
	return nil
}

// PasskeysAllowed refuses a passkey sign-in or registration of anyone but
// a guest or an emergency account while the workspace is "SSO only". A
// sign-in runs it in its transaction after it updated the passkey, the
// row every change of who keeps one locks first.
func PasskeysAllowed(ctx context.Context, store identity.Store, userID uuid.UUID, role identity.Role) error {
	if role == identity.RoleGuest {
		return nil
	}
	rules, err := store.SignOnRules(ctx)
	if err != nil {
		return fmt.Errorf("read the sign-on rules: %w", err)
	}
	if !rules.SSOOnly {
		return nil
	}
	listed, err := store.EmergencyAccounts(ctx)
	if err != nil {
		return fmt.Errorf("list the emergency accounts: %w", err)
	}
	if role == identity.RoleAdmin && slices.Contains(listed, userID) {
		return nil
	}
	return identity.ErrForbidden
}

func mapIDs(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}
