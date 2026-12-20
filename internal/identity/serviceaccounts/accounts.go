// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// MaxPersonal is how many enabled service accounts one person owns at a
// time: enough for the AI tools of one person, not a way around the
// admins' service accounts.
const MaxPersonal = 5

// MaxOwned is how many one person owns in all, disabled ones too: an
// owner cannot enable one again, so without it creating and disabling
// would add accounts and audit entries without end.
const MaxOwned = 25

// NewServiceAccount is what createServiceAccount asks for. A zero Role is
// a member; a nil Personal is the caller's own unless they act as admin.
type NewServiceAccount struct {
	DisplayName string
	Role        identity.Role
	Personal    *bool
}

// CreateServiceAccount creates an account for a script, an integration or
// an AI tool, from a browser session (ADR 0009). An admin's is the
// workspace's unless personal; anyone else's is personal: owned by the
// caller, a member, as the workspace's ServiceAccountCreation allows and
// at most MaxPersonal enabled. Guests create none.
func (s *Service) CreateServiceAccount(ctx context.Context, req NewServiceAccount) (identity.User, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return identity.User{}, err
	}
	role, personal, err := newAccount(p, req)
	if err != nil {
		return identity.User{}, err
	}
	name, err := identity.NormalizeName("display name", req.DisplayName)
	if err != nil {
		return identity.User{}, err
	}
	u, err := accounts.NewServiceAccount(s.kernel, uuid.New(), p.UserID, name, role)
	if err != nil {
		return identity.User{}, err
	}
	details := map[string]string{"role": string(role)}
	if personal {
		u.OwnerID, details["owner"] = &p.UserID, p.UserID.String()
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if personal {
			if err := mayOwn(ctx, tx, p); err != nil {
				return err
			}
		}
		if err := tx.InsertUser(ctx, u); err != nil {
			return fmt.Errorf("create service account: %w", err)
		}
		return nil
	})
	if err != nil {
		return identity.User{}, err
	}
	s.kernel.Record(ctx, p, audit.ServiceAccountCreated, identity.UserTarget(u.ID), details)
	return u, nil
}

// newAccount is the role and ownership req asks of p: a member when no role
// is named, p's own unless p acts as an admin and says otherwise.
func newAccount(p identity.Principal, req NewServiceAccount) (identity.Role, bool, error) {
	personal := !p.ActsAsAdmin()
	if req.Personal != nil {
		personal = *req.Personal
	}
	role := cmp.Or(req.Role, identity.RoleMember)
	switch {
	case p.Guest(), !personal && !p.ActsAsAdmin():
		return "", false, identity.ErrForbidden
	case personal && role != identity.RoleMember:
		return "", false, fmt.Errorf("%w: role: a personal service account is a member", identity.ErrInvalidInput)
	// A script acts as an admin or a member; guest and compliance are
	// people's roles (Role.NeedsAdminToGrant names the others).
	case role != identity.RoleAdmin && role.NeedsAdminToGrant():
		return "", false, fmt.Errorf("%w: role: a service account is an admin or a member", identity.ErrInvalidInput)
	}
	return role, personal, nil
}

// ErrTooManyPersonal refuses a person's service account beyond
// MaxPersonal enabled ones.
var ErrTooManyPersonal = fmt.Errorf("%w: at most %d enabled service accounts of your own; disable one first", identity.ErrConflict, MaxPersonal)

// ErrTooManyOwned refuses a person's service account beyond MaxOwned in
// all.
var ErrTooManyOwned = fmt.Errorf("%w: at most %d service accounts of your own in all; ask an admin", identity.ErrConflict, MaxOwned)

// mayOwn refuses p another account of their own, in the transaction tx
// that inserts it: when the workspace lets only admins create service
// accounts and p acts as none, or when p has MaxPersonal enabled or
// MaxOwned in all. It locks p's account first (LockUser), so creations at
// the same moment count one after the other and none passes the limits.
func mayOwn(ctx context.Context, tx identity.Store, p identity.Principal) error {
	if err := tx.LockUser(ctx, p.UserID); err != nil {
		return fmt.Errorf("lock your account: %w", err)
	}
	w, err := tx.Workspace(ctx)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	if !w.ServiceAccountCreation.Allows(p) {
		return identity.ErrForbidden
	}
	owned, err := tx.ServiceAccountsOwnedBy(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("read your service accounts: %w", err)
	}
	if len(owned) >= MaxOwned {
		return ErrTooManyOwned
	}
	if enabled := len(slices.DeleteFunc(owned, func(u identity.User) bool { return u.Disabled })); enabled >= MaxPersonal {
		return ErrTooManyPersonal
	}
	return nil
}

// MyServiceAccounts lists the caller's own service accounts, disabled
// ones too, oldest first.
func (s *Service) MyServiceAccounts(ctx context.Context) ([]identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.ServiceAccountsOwnedBy(ctx, p.UserID)
}

// DisableMyServiceAccount disables one of the caller's own service
// accounts and ends its keys; ErrNotFound for any other account. An admin
// disables any account through the core's DisableUser.
func (s *Service) DisableMyServiceAccount(ctx context.Context, accountID uuid.UUID) (identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.User{}, err
	}
	u, err := s.store.UserByID(ctx, accountID)
	if err != nil {
		return identity.User{}, err
	}
	if !ownedBy(u, p.UserID) {
		return identity.User{}, identity.ErrNotFound
	}
	if u.Disabled {
		return u, nil
	}
	u, err = accounts.Disable(ctx, s.kernel, accountID, nil)
	if err != nil {
		return identity.User{}, err
	}
	s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(accountID), map[string]string{"owner": p.UserID.String()})
	return u, nil
}

// ownedBy reports whether u is a service account of owner's own.
func ownedBy(u identity.User, owner uuid.UUID) bool {
	return u.Kind == identity.KindService && u.OwnerID != nil && *u.OwnerID == owner
}

// CreateServiceAccountKey issues a key for a service account, from a
// browser session signed in within identity.FreshSession: an admin's for
// the workspace's accounts, the owner's for their own while the
// workspace's ServiceAccountCreation lets them create one. Nobody else
// issues a key for a person's account, so it never acts for anyone but
// its owner's tool.
func (s *Service) CreateServiceAccountKey(ctx context.Context, accountID uuid.UUID, req identity.NewAPIKey) (identity.IssuedAPIKey, error) {
	if _, err := s.kernel.RequireFreshSession(ctx); err != nil {
		return identity.IssuedAPIKey{}, err
	}
	p, account, err := s.serviceAccount(ctx, accountID)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	switch keyless, err := s.store.Keyless(ctx, accountID); {
	case err != nil:
		return identity.IssuedAPIKey{}, err
	case keyless:
		return identity.IssuedAPIKey{}, fmt.Errorf("%w: a workflow's account holds no key", identity.ErrForbidden)
	}
	if account.OwnerID != nil {
		if err := s.mayIssueOwn(ctx, p, account); err != nil {
			return identity.IssuedAPIKey{}, err
		}
	}
	return keys.Issue(ctx, s.kernel, p, account, req)
}

// mayIssueOwn refuses a key for a person's account but by its owner, who
// is no guest, while the workspace lets them create one, for an enabled
// account.
func (s *Service) mayIssueOwn(ctx context.Context, p identity.Principal, account identity.User) error {
	switch {
	case !ownedBy(account, p.UserID), p.Guest():
		return identity.ErrForbidden
	case account.Disabled:
		return fmt.Errorf("%w: the service account is disabled", identity.ErrConflict)
	}
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	if !w.ServiceAccountCreation.Allows(p) {
		return identity.ErrForbidden
	}
	return nil
}

// MayChangeWebhook refuses setting or rotating the webhook of the service
// account accountID, which decides where what reaches the account goes,
// but as issuing it a key: from a browser session signed in within
// identity.FreshSession, and for a person's account by its owner while
// the workspace's ServiceAccountCreation lets them create one; never for
// a keyless account (a workflow's), whose messages reach no tool. The
// integrations module asks it; who manages which account it checks
// itself.
func (s *Service) MayChangeWebhook(ctx context.Context, accountID uuid.UUID) error {
	p, err := s.kernel.RequireFreshSession(ctx)
	if err != nil {
		return err
	}
	switch keyless, err := s.store.Keyless(ctx, accountID); {
	case err != nil:
		return err
	case keyless:
		return fmt.Errorf("%w: a workflow's account has no webhook", identity.ErrForbidden)
	}
	account, err := s.store.UserByID(ctx, accountID)
	if err != nil || account.OwnerID == nil {
		return err
	}
	return s.mayIssueOwn(ctx, p, account)
}

// ServiceAccountKeys lists a service account's live keys.
func (s *Service) ServiceAccountKeys(ctx context.Context, accountID uuid.UUID) ([]identity.APIKey, error) {
	if _, _, err := s.serviceAccount(ctx, accountID); err != nil {
		return nil, err
	}
	return s.store.APIKeysOfUser(ctx, accountID, s.kernel.Now())
}

// RevokeServiceAccountKey revokes one of a service account's keys.
func (s *Service) RevokeServiceAccountKey(ctx context.Context, accountID, keyID uuid.UUID) error {
	p, _, err := s.serviceAccount(ctx, accountID)
	if err != nil {
		return err
	}
	return keys.Revoke(ctx, s.kernel, p, keyID, accountID)
}

// ErrProvisioningAccount refuses the keys of a provisioning connection's
// service account here: its one key comes from createScimConnection and
// rotateScimToken (docs/explanation/provisioning.md), so a rotation leaves no other key working.
var ErrProvisioningAccount = fmt.Errorf("%w: the service account is a provisioning (SCIM) connection's; "+
	"its token comes from rotateScimToken", identity.ErrConflict)

// serviceAccount checks that the caller is in a browser session and that
// id is a service account they manage: an admin any, a person their own
// (people manage their own keys through the API key operations).
func (s *Service) serviceAccount(ctx context.Context, id uuid.UUID) (identity.Principal, identity.User, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return identity.Principal{}, identity.User{}, err
	}
	account, err := s.store.UserByID(ctx, id)
	if err != nil {
		return identity.Principal{}, identity.User{}, err
	}
	switch {
	case account.Kind != identity.KindService:
		return identity.Principal{}, identity.User{}, identity.ErrNotFound
	case !p.ActsAsAdmin() && !ownedBy(account, p.UserID):
		return identity.Principal{}, identity.User{}, identity.ErrForbidden
	}
	switch _, err := s.store.ProvisioningAccountOf(ctx, id); {
	case err == nil:
		return identity.Principal{}, identity.User{}, ErrProvisioningAccount
	case !errors.Is(err, identity.ErrNotFound):
		return identity.Principal{}, identity.User{}, err
	}
	return p, account, nil
}

// CreateIntegrationAccount creates the service account an integration
// (a webhook, a slash command) posts as: a member without keys. Any
// signed-in caller may; the integrations module calls it only after
// checking that the caller manages what the integration belongs to.
func (s *Service) CreateIntegrationAccount(ctx context.Context, displayName string) (identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.User{}, err
	}
	name, err := identity.NormalizeName("display name", displayName)
	if err != nil {
		return identity.User{}, err
	}
	return accounts.InsertService(ctx, s.kernel, uuid.New(), p.UserID, name, identity.RoleMember)
}

// CreateWorkflowAccount creates the service account a workflow posts as
// (docs/explanation/workflows.md, "Identity"): an integration account that never holds a key
// or grant, so only the workflows module acts as it, without a key, and
// nobody, an admin neither, can take it into a tool. Like
// CreateIntegrationAccount it trusts the module to have checked the
// caller.
func (s *Service) CreateWorkflowAccount(ctx context.Context, displayName string) (identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.User{}, err
	}
	name, err := identity.NormalizeName("display name", displayName)
	if err != nil {
		return identity.User{}, err
	}
	u, err := accounts.NewServiceAccount(s.kernel, uuid.New(), p.UserID, name, identity.RoleMember)
	if err != nil {
		return identity.User{}, err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		if err := tx.InsertUser(ctx, u); err != nil {
			return fmt.Errorf("create workflow account: %w", err)
		}
		return tx.InsertKeylessAccount(ctx, u.ID, u.CreatedAt)
	})
	return u, err
}

// DisableIntegrationAccount disables the service account of a deleted
// integration, or of one whose creation failed, so nothing acts as it
// any more. Like CreateIntegrationAccount it trusts the integrations
// module to have checked the caller; it refuses anything but a service
// account without keys of its own role (a member).
func (s *Service) DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	u, err := s.store.UserByID(ctx, accountID)
	if err != nil {
		return err
	}
	if u.Kind != identity.KindService || u.Role != identity.RoleMember {
		return identity.ErrForbidden
	}
	if _, err := accounts.Disable(ctx, s.kernel, accountID, nil); err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(accountID), map[string]string{"integration": "removed"})
	return nil
}

// MayUseOwn refuses the caller acting through accountID, their own
// service account, beyond what issuing it a key allows (mayIssueOwn): as
// its owner, no guest, while the workspace's ServiceAccountCreation lets
// them create one, for an enabled account. The caller counts as their
// account, not the key they call with, so an admin's key without admin
// scopes is still an admin's. The scheduled messages module asks it
// before an owner sends what their account proposed.
func (s *Service) MayUseOwn(ctx context.Context, accountID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	account, err := s.store.UserByID(ctx, accountID)
	if err != nil {
		return err
	}
	return s.mayIssueOwn(ctx, identity.Principal{UserID: p.UserID, Role: p.Role}, account)
}
