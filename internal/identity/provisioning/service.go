// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package provisioning is identity's part for the accounts an identity
// provider manages over SCIM (docs/explanation/provisioning.md): a connection per sign-on
// provider, the service account and key it calls with, and the steps on
// the people it creates, changes, deactivates and removes. The scim
// module speaks the protocol and calls these steps; identity alone
// decides what a managed account may change.
package provisioning

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// Store is what provisioning needs beside identity.Store;
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	SignOnProvider(ctx context.Context, id uuid.UUID) (signon.SignOnProvider, error)
	SignOnProviders(ctx context.Context) ([]signon.SignOnProvider, error)
	// InsertSignOnLink returns identity.ErrSignOnTaken when the provider
	// and the subject are linked already.
	InsertSignOnLink(ctx context.Context, l identity.SignOnLink) error
	SignOnLinkBySubject(ctx context.Context, providerID uuid.UUID, subject string) (identity.SignOnLink, error)
	DeleteSignOnLink(ctx context.Context, id, userID uuid.UUID) error
	// RevokePendingInvites revokes the pending invitations of email.
	RevokePendingInvites(ctx context.Context, email string, at time.Time) error
	// InsertProvisioningAccount returns identity.ErrConflict when the
	// provider has one.
	InsertProvisioningAccount(ctx context.Context, a identity.ProvisioningAccount) error
	ProvisioningAccounts(ctx context.Context) ([]identity.ProvisioningAccount, error)
	ProvisioningAccountOf(ctx context.Context, accountID uuid.UUID) (identity.ProvisioningAccount, error)
	DeleteProvisioningAccount(ctx context.Context, accountID uuid.UUID) error
	// RecordProvisioningSync notes a request at at, and its failure when
	// not nil.
	RecordProvisioningSync(ctx context.Context, accountID uuid.UUID, at time.Time, failure *string) error
	// InsertManagedAccount returns identity.ErrConflict when the provider
	// manages another account with the external id.
	InsertManagedAccount(ctx context.Context, m identity.Managed) error
	ManagedAccount(ctx context.Context, userID uuid.UUID) (identity.Managed, error)
	UpdateManagedAccount(ctx context.Context, m identity.Managed) error
	DeleteManagedAccount(ctx context.Context, userID uuid.UUID) error
	// ManagedAccounts is a page of the provider's accounts and how many
	// match in all.
	ManagedAccounts(ctx context.Context, providerID uuid.UUID, q UserQuery) ([]identity.Managed, int, error)
	// ManagedOf is those of ids the provider manages and has not removed.
	ManagedOf(ctx context.Context, providerID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	// SetUserEmail sets the address the provider sent, which is no longer
	// confirmed by mail (invitations.Store.EmailConfirmed);
	// identity.ErrConflict when another account has the address.
	SetUserEmail(ctx context.Context, userID uuid.UUID, email string) error
	SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error
	// ChangeProfile writes the fields of change that are set; provisioning
	// sets the title only.
	ChangeProfile(ctx context.Context, userID uuid.UUID, change people.ProfileChange, at time.Time) error
}

// Service is the part on identity's Kernel.
type Service struct {
	kernel identity.Kernel
	store  Store
	// groups is nil until the groups module sets it.
	groups Groups
}

// Groups are the groups providers manage; the groups module answers it.
type Groups interface {
	// LeaveManaged takes the account out of the provider's groups, in ctx's
	// transaction.
	LeaveManaged(ctx context.Context, providerID, userID uuid.UUID) error
}

// SetGroups sets the groups an account leaves when its provider removes
// it.
func (s *Service) SetGroups(g Groups) { s.groups = g }

// leaveGroups ends the memberships the provider gave the account.
func (s *Service) leaveGroups(ctx context.Context, m identity.Managed) error {
	if s.groups == nil {
		return nil
	}
	if err := s.groups.LeaveManaged(ctx, m.ProviderID, m.UserID); err != nil {
		return fmt.Errorf("leave the provider's groups: %w", err)
	}
	return nil
}

// New builds the part on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}

// Account is what a provider sets of a person: its id for them (also
// their link's subject), their address (SCIM's userName), name, title
// and whether they may sign in.
type Account struct {
	ExternalID, Email, DisplayName string
	// Title is SCIM's title; nil when the resource has none, which leaves
	// a title the provider never managed to the person.
	Title  *string
	Active bool
}

// Provisioned is a managed person as their provider reads them.
type Provisioned struct {
	User    identity.User
	Managed identity.Managed
	// Title is the profile's title, which the resource shows while the
	// provider manages it.
	Title string
}

// Active is what the provider reads as active: the account is enabled.
func (p Provisioned) Active() bool { return !p.User.Disabled }

// UserQuery filters a provider's accounts by address or its id for them
// and pages them: Offset from 0, at most Limit.
type UserQuery struct {
	Email, ExternalID string
	Offset, Limit     int
}

// MaxPage is the most accounts one page lists.
const MaxPage = 100

// ManagedOf is those of ids that providerID manages and has not removed:
// the only accounts its groups take, so a connection reaches no account
// of another provider and none an admin made.
func (s *Service) ManagedOf(ctx context.Context, providerID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.store.ManagedOf(ctx, providerID, ids)
}

// ProviderNames names every sign-on provider, for the marks of what one
// manages (a group); the names are public, as the sign-in page lists
// them.
func (s *Service) ProviderNames(ctx context.Context) (map[uuid.UUID]string, error) {
	all, err := s.store.SignOnProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(all))
	for _, p := range all {
		out[p.ID] = p.Name
	}
	return out, nil
}
