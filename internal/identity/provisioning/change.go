// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// locked runs fn on one of the caller's accounts in a transaction, under
// the written lock order (internal/identity/README.md): the sign-on
// rules shared, the admins when the change may disable (disable, so the
// last admin stays), then the account itself (waysin.Of), as a sign-on
// claiming an account and an invitation adding a passkey take it. An
// emergency account is refused while "SSO only" is on: it is the way in
// when the provider fails, which the provider must not take away.
// removed lets fn see an account the provider removed.
func (s *Service) locked(
	ctx context.Context, c identity.ProvisioningAccount, id uuid.UUID, removed, mayDisable bool, fn func(context.Context, Store, Provisioned) error,
) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := refuseEmergency(ctx, tx, id); err != nil {
			return err
		}
		if mayDisable {
			if _, err := tx.LockAdmins(ctx); err != nil {
				return fmt.Errorf("lock the admins: %w", err)
			}
		}
		if _, _, err := waysin.Of(ctx, tx, id); err != nil {
			return err
		}
		p, err := s.provisioned(ctx, tx, c, id)
		if errors.Is(err, identity.ErrNotFound) && removed {
			p, err = s.removed(ctx, tx, c, id)
		}
		if err != nil {
			return err
		}
		return fn(ctx, tx, p)
	})
}

// refuseEmergency shares the sign-on rules and refuses an emergency
// account while "SSO only" is on.
func refuseEmergency(ctx context.Context, tx Store, id uuid.UUID) error {
	rules, err := tx.ShareSignOnRules(ctx)
	if err != nil {
		return fmt.Errorf("read the sign-on rules: %w", err)
	}
	if !rules.SSOOnly {
		return nil
	}
	listed, err := tx.EmergencyAccounts(ctx)
	if err != nil {
		return fmt.Errorf("list the emergency accounts: %w", err)
	}
	if slices.Contains(listed, id) {
		return fmt.Errorf("%w: the account is an emergency account while the workspace is SSO only; an admin changes it", identity.ErrConflict)
	}
	return nil
}

// removed is an account the caller's provider removed.
func (s *Service) removed(ctx context.Context, tx Store, c identity.ProvisioningAccount, id uuid.UUID) (Provisioned, error) {
	m, err := tx.ManagedAccount(ctx, id)
	if err != nil {
		return Provisioned{}, err
	}
	if m.ProviderID != c.ProviderID || m.RemovedAt == nil {
		return Provisioned{}, identity.ErrNotFound
	}
	u, err := tx.UserByID(ctx, id)
	return Provisioned{User: u, Managed: m}, err
}

// changes are what one change did, for its audit entries and for what
// ends after the commit.
type changes struct {
	fields      []string
	deactivated bool
	ended       accounts.Disabled
	// notices are what the person is told: a link to a new subject, an
	// address the provider replaced.
	notices []identity.Notice
	// relinked names the subjects of a moved link.
	relinked map[string]string
}

// edit makes of an account as it is, locked, what the provider wants it to
// be.
type edit func(Provisioned) (Account, error)

// to is the edit that sets the account to a, whatever it is.
func to(a Account) edit { return func(Provisioned) (Account, error) { return a, nil } }

// change sets the account to what e makes of it, which mayDisable says can
// disable it; revive brings back one the provider removed (a create of the
// same person). A deactivation whose new address the store refuses is made
// again without it.
func (s *Service) change(ctx context.Context, c identity.ProvisioningAccount, id uuid.UUID, e edit, mayDisable, revive bool) (Provisioned, error) {
	provider, err := s.store.SignOnProvider(ctx, c.ProviderID)
	if err != nil {
		return Provisioned{}, err
	}
	var done changes
	leaves, keepAddress := false, false
	attempt := func(ctx context.Context, tx Store, p Provisioned) error {
		if revive && p.Managed.RemovedAt == nil {
			return fmt.Errorf("%w: userName: the account exists", identity.ErrConflict)
		}
		a, err := e(p)
		if err != nil {
			return err
		}
		if !a.Active && !revive { // a create of someone removed: disabled already
			leaves, a = true, leaving(p, a, keepAddress)
		}
		if err := s.apply(ctx, tx, p, a, provider, &done); err != nil || !revive {
			return err
		}
		// One removed by an earlier release, or added to a group at the
		// moment it was removed, is still in the groups.
		return s.leaveGroups(ctx, p.Managed)
	}
	err = s.locked(ctx, c, id, revive, mayDisable, attempt)
	if _, refused := errors.AsType[addressRefused](err); refused && leaves {
		done, keepAddress = changes{}, true
		err = s.locked(ctx, c, id, revive, mayDisable, attempt)
	}
	if err != nil {
		return Provisioned{}, err
	}
	s.recordChange(ctx, id, revive, done)
	return s.provisioned(ctx, s.store, c, id)
}

// apply writes what differs between the account p and a, and notes it in
// done.
func (s *Service) apply(ctx context.Context, tx Store, p Provisioned, a Account, provider signon.SignOnProvider, done *changes) error {
	m := p.Managed
	if a.ExternalID != m.ExternalID {
		linked, err := s.relink(ctx, tx, p.User, provider, m, a.ExternalID)
		if err != nil {
			return err
		}
		done.notices = append(done.notices, *linked)
		done.relinked = map[string]string{"previous": m.ExternalID, "externalId": a.ExternalID}
		m.ExternalID, done.fields = a.ExternalID, append(done.fields, "externalId")
	}
	if err := s.reprofile(ctx, tx, p, a, &m, done); err != nil {
		return err
	}
	if err := s.activate(ctx, tx, p.User, &m, a.Active, done); err != nil {
		return err
	}
	if len(done.fields) > 0 {
		if err := tx.Emit(ctx, identity.ProfileEvent(p.User.ID)); err != nil {
			return err
		}
	}
	m.RemovedAt, m.UpdatedAt = nil, s.kernel.Now()
	return tx.UpdateManagedAccount(ctx, m)
}

// leaving is a, which deactivates the account p, without what could refuse
// the deactivation: a leaver's access ends whatever else the request
// changes. The provider's id stays, and is taken from a later request that
// keeps the account active; so does the address of an admin's or a
// compliance account (refusePrivileged), any when the request has none
// (normalizeChange), and any with keepAddress.
func leaving(p Provisioned, a Account, keepAddress bool) Account {
	a.ExternalID = p.Managed.ExternalID
	if keepAddress || a.Email == "" || privileged(p.User) {
		a.Email = p.User.Email
	}
	return a
}

// addressRefused is the store's refusal of a new address, another
// account's say, which rolled the change back.
type addressRefused struct{ error }

func (e addressRefused) Unwrap() error { return e.error }

func (s *Service) recordChange(ctx context.Context, id uuid.UUID, revive bool, done changes) {
	switch {
	case revive:
		s.record(ctx, audit.ScimUserCreated, id, nil)
	case len(done.fields) > 0:
		s.record(ctx, audit.ScimUserUpdated, id, map[string]string{"fields": strings.Join(done.fields, ",")})
	}
	if done.relinked != nil {
		s.record(ctx, audit.ScimUserRelinked, id, done.relinked)
		s.kernel.SessionsEnded(ctx, id)
	}
	if done.deactivated {
		s.record(ctx, audit.ScimUserDeactivated, id, nil)
	}
	accounts.Ended(ctx, s.kernel, principal(ctx), done.ended)
	for _, n := range done.notices {
		s.kernel.Unsent(ctx, principal(ctx), n)
	}
}

// relink moves the account's link of the provider to its new id for them
// and returns the notice of it. Whoever signs in as that subject is the
// account from then on, so an admin's or a compliance account's link never
// moves (refusePrivileged). Any other account's sessions and keys end, as
// they came from the old subject.
func (s *Service) relink(
	ctx context.Context, tx Store, u identity.User, p signon.SignOnProvider, m identity.Managed, external string,
) (*identity.Notice, error) {
	if err := refusePrivileged(u, "externalId"); err != nil {
		return nil, err
	}
	if err := leaveSubject(ctx, tx, u, m, s.kernel.Now()); err != nil {
		return nil, err
	}
	return s.link(ctx, tx, u.ID, p, external)
}

// refusePrivileged refuses to give an admin's or a compliance account a way
// in or another address through provisioning: one admin, or a leaked token,
// would otherwise take the account over with a subject of its choosing, or
// have its mail
// (docs/explanation/provisioning.md). An admin makes it a member first,
// which takes from the account what its role held.
func refusePrivileged(u identity.User, field string) error {
	if privileged(u) {
		return fmt.Errorf("%w: %s: the account is an admin's or a compliance account; an admin makes it a member first", identity.ErrConflict, field)
	}
	return nil
}

func privileged(u identity.User) bool {
	return u.Role == identity.RoleAdmin || u.Role == identity.RoleCompliance
}

// leaveSubject removes the account's link to its provider's id for them,
// if it has it, and ends the sessions and keys it may have given: the
// caller links a new subject (relink, an adoption). The caller
// tells the api after the commit (Kernel.SessionsEnded).
func leaveSubject(ctx context.Context, tx Store, u identity.User, m identity.Managed, now time.Time) error {
	id := u.ID
	if err := tx.RevokeSessionsOfUser(ctx, id, now); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	if err := identity.EmitSessionsEnded(ctx, tx, id); err != nil {
		return err
	}
	if _, err := identity.RevokeAPIKeys(ctx, tx, id, u.Kind, now); err != nil {
		return err
	}
	old, err := tx.SignOnLinkBySubject(ctx, m.ProviderID, m.ExternalID)
	switch {
	case err == nil && old.UserID == id:
		if err := tx.DeleteSignOnLink(ctx, old.ID, id); err != nil {
			return fmt.Errorf("remove the old link: %w", err)
		}
	case err != nil && !errors.Is(err, identity.ErrNotFound):
		return fmt.Errorf("look up the link: %w", err)
	}
	return nil
}

// moveAddress sets the managed address. An admin's or a compliance
// account keeps its address (refusePrivileged): its security notices would
// go to whoever holds the token. A new address is no longer
// confirmed by mail, so no admin recovers the account to it, and the one
// it replaced gets a notice. The open invitations to either address are
// revoked: one to the old address would otherwise still recover the
// account, and one to the new address is for another account.
func (s *Service) moveAddress(ctx context.Context, tx Store, u identity.User, email string, done *changes) error {
	if err := refusePrivileged(u, "userName"); err != nil {
		return err
	}
	if err := tx.SetUserEmail(ctx, u.ID, email); err != nil {
		return addressRefused{taken(err)}
	}
	notice := identity.Notice{UserID: u.ID, Kind: identity.NoticeAddressChanged, Previous: u.Email}
	if err := s.kernel.Notify(ctx, tx, notice); err != nil {
		return err
	}
	done.notices = append(done.notices, notice)
	for _, address := range []string{u.Email, email} {
		if err := tx.RevokePendingInvites(ctx, address, s.kernel.Now()); err != nil {
			return fmt.Errorf("revoke invitations: %w", err)
		}
	}
	done.fields = append(done.fields, "userName")
	return nil
}

// rename sets the managed address and name.
func (s *Service) rename(ctx context.Context, tx Store, u identity.User, a Account, done *changes) error {
	if a.Email != u.Email {
		if err := s.moveAddress(ctx, tx, u, a.Email, done); err != nil {
			return err
		}
	}
	name, err := accounts.PersonName(a.Email, a.DisplayName)
	if err != nil {
		return err
	}
	if name != u.DisplayName {
		if err := tx.SetDisplayName(ctx, u.ID, name); err != nil {
			return err
		}
		done.fields = append(done.fields, "displayName")
	}
	return nil
}

// disable disables the account, which locked took the admins for, unless
// it is the last admin's.
func disable(ctx context.Context, tx Store, u identity.User, now time.Time) (accounts.Disabled, error) {
	if err := waysin.KeepsAnotherAdmin(ctx, tx, u); err != nil {
		return accounts.Disabled{}, err
	}
	return accounts.DisableIn(ctx, tx, u.ID, now)
}

// activate disables the account for active false, and enables it for
// true only when the provider disabled it.
func (s *Service) activate(ctx context.Context, tx Store, u identity.User, m *identity.Managed, active bool, done *changes) error {
	switch {
	case !active && !u.Disabled:
		ended, err := disable(ctx, tx, u, s.kernel.Now())
		if err != nil {
			return err
		}
		m.DisabledByProvider, done.ended, done.deactivated = true, ended, true
	case active && u.Disabled && m.DisabledByProvider:
		if err := accounts.EnableIn(ctx, tx, u.ID); err != nil {
			return err
		}
		m.DisabledByProvider = false
	default:
		return nil
	}
	done.fields = append(done.fields, "active")
	return nil
}

// reprofile sets the managed address, name and title.
func (s *Service) reprofile(ctx context.Context, tx Store, p Provisioned, a Account, m *identity.Managed, done *changes) error {
	if err := s.rename(ctx, tx, p.User, a, done); err != nil {
		return err
	}
	return s.retitle(ctx, tx, p, a.Title, m, done)
}

// retitle sets the title a provider sends, which it then manages; a
// resource without one clears the title the provider managed and leaves
// it to the person again (SCIM's PUT replaces the resource whole).
func (s *Service) retitle(ctx context.Context, tx Store, p Provisioned, title *string, m *identity.Managed, done *changes) error {
	switch {
	case title != nil && (!m.TitleManaged || *title != p.Title):
	case title == nil && m.TitleManaged:
		title = new("")
	default:
		return nil
	}
	if err := tx.ChangeProfile(ctx, p.User.ID, people.ProfileChange{Title: title}, s.kernel.Now()); err != nil {
		return err
	}
	m.TitleManaged = *title != ""
	done.fields = append(done.fields, "title")
	return nil
}
