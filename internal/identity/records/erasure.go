// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// AccountData is what identity holds about a person, for their data export.
type AccountData struct {
	User        identity.User
	Profile     identity.Profile
	Preferences identity.Preferences
	// Access is how the account signs in and what it is part of, without
	// a token, secret or credential (accountaccess.go).
	Access Access
}

// AccountData returns an account with its profile, preferences and
// access. It
// checks no caller; the asking module does (compliance, for the person's
// own export).
func (s *Service) AccountData(ctx context.Context, userID uuid.UUID) (AccountData, error) {
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return AccountData{}, err
	}
	out := AccountData{User: u, Preferences: identity.DefaultPreferences, Profile: identity.Profile{UserID: userID}}
	if pr, err := s.store.ProfileOf(ctx, userID); err == nil {
		out.Profile = pr
	} else if !errors.Is(err, identity.ErrNotFound) {
		return AccountData{}, err
	}
	if pref, err := s.store.PreferencesOf(ctx, userID); err == nil {
		out.Preferences = pref
	} else if !errors.Is(err, identity.ErrNotFound) {
		return AccountData{}, err
	}
	out.Access, err = s.accessOf(ctx, userID)
	return out, err
}

// CheckDeletion answers whether the caller may delete the account: their
// own from a browser session signed in within identity.FreshSession, or, acting as
// admin, another person's (an admin's only from a browser session, as
// disabling one). Only people's accounts are deleted this way: service
// accounts go with their integration, assistants are disabled.
func (s *Service) CheckDeletion(ctx context.Context, userID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if userID == p.UserID {
		_, err := s.kernel.RequireFreshSession(ctx)
		return err
	}
	if !p.ActsAsAdmin() {
		return identity.ErrForbidden
	}
	target, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if target.Kind != identity.KindPerson {
		return fmt.Errorf("%w: userId: only a person's account is deleted; disable an assistant or delete its integration", identity.ErrInvalidInput)
	}
	if target.Role == identity.RoleAdmin && p.ViaKey() {
		return identity.ErrForbidden
	}
	return nil
}

// EraseAccount ends a person's account for good (GDPR Art. 17): its
// sessions, keys and passkeys, its profile, avatar and preferences, the
// invitations to its address and those it issued go; the assistants it
// owns are disabled and become the organization's, which admins manage.
// What stays is a disabled row without address or name, so the ids in
// messages, runs and audit entries point to an account that no longer
// resolves. The workspace keeps an admin: erasing the last one is
// refused. It checks no caller (CheckDeletion does); for an account erased
// already it only ends its access and deletes its avatar files again, so
// an interrupted deletion can be repeated.
func (s *Service) EraseAccount(ctx context.Context, userID uuid.UUID) error {
	erased, err := s.store.Erased(ctx, userID)
	if err != nil {
		return err
	}
	if erased {
		// A deletion that stopped after its transaction ends what it had
		// not ended yet; both steps may run again.
		s.kernel.AccessEnded(ctx, userID)
		return s.kernel.DropAvatar(ctx, userID, false)
	}
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.Kind != identity.KindPerson {
		return fmt.Errorf("%w: userId: only a person's account is erased", identity.ErrInvalidInput)
	}
	now := s.kernel.Now()
	var released []uuid.UUID
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := lockErased(ctx, tx, userID); err != nil {
			return err
		}
		if err := tx.RevokeInvitesIssuedBy(ctx, userID, now); err != nil {
			return fmt.Errorf("revoke invitations: %w", err)
		}
		if released, err = tx.EraseUser(ctx, userID, now); err != nil {
			return fmt.Errorf("erase the account: %w", err)
		}
		return endErased(ctx, tx, userID, released, now)
	})
	if err != nil {
		return err
	}
	p, _ := identity.PrincipalFrom(ctx) // the actor of the entries; none in a retried erasure
	for _, id := range released {
		s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(id), map[string]string{"owner": userID.String()})
	}
	for _, id := range append([]uuid.UUID{userID}, released...) {
		s.kernel.AccessEnded(ctx, id)
	}
	return s.kernel.DropAvatar(ctx, userID, false)
}

// lockErased locks what an erasure changes and refuses to take the last
// admin away. The passkeys it deletes come first, then the admins: the
// lock order of turning "SSO only" on (emergency.TurnOn), which would
// otherwise wait on these passkeys while this waits on the admins. Then
// the account, which a sign-in locks before it stores a session: this
// one's rows are deleted before the account ends.
func lockErased(ctx context.Context, tx Store, userID uuid.UUID) error {
	if err := tx.LockPasskeysOf(ctx, userID); err != nil {
		return fmt.Errorf("lock the passkeys: %w", err)
	}
	if _, err := tx.LockAdmins(ctx); err != nil {
		return fmt.Errorf("lock the admins: %w", err)
	}
	// The role as it is now: they may have been made an admin since.
	u, err := tx.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := waysin.KeepsAnotherAdmin(ctx, tx, u); err != nil {
		return err
	}
	if err := tx.LockUser(ctx, userID); err != nil {
		return fmt.Errorf("lock the account: %w", err)
	}
	return nil
}

// RemovedAccounts lists the deleted accounts for everyone signed in, so a
// client names their messages, memberships and reactions a removed account
// instead of an account it merely cannot see. It gives ids only.
func (s *Service) RemovedAccounts(ctx context.Context) ([]uuid.UUID, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	return s.store.ErasedIDs(ctx)
}

// endErased ends the access of the accounts an erasure released, which
// are disabled, as a disable ends it, and tells of the erased account: its
// row stays disabled (account.disabled, which chat hears for its direct
// conversations) and the directory drops it.
func endErased(ctx context.Context, tx Store, userID uuid.UUID, released []uuid.UUID, now time.Time) error {
	for _, id := range released {
		if err := accounts.EndAccess(ctx, tx, id, now); err != nil {
			return err
		}
	}
	if err := tx.Emit(ctx, identity.AccountDisabledEvent(userID)); err != nil {
		return err
	}
	return tx.Emit(ctx, identity.ProfileEvent(userID))
}

// ErasedAfter lists up to limit erased accounts by id after the cursor,
// for a module that finishes an erasure a legal hold held back once the
// hold is released. It checks no caller.
func (s *Service) ErasedAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.store.ErasedIDsAfter(ctx, after, limit)
}

// Erased reports whether the account is one EraseAccount ended; an account
// that is gone or never was is identity.ErrNotFound. It checks no caller.
func (s *Service) Erased(ctx context.Context, userID uuid.UUID) (bool, error) {
	return s.store.Erased(ctx, userID)
}
