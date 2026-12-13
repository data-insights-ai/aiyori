// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package people is how people see each other and themselves: the
// directory and its search, profiles, preferences, the admins' list of
// accounts and the accounts named in a text. It is a part of identity's
// core on its Kernel; the accounts and their records are the root's.
package people

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the lists, profiles and preferences of
// people. internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// ProvisioningAccounts are the provisioning connections' service
	// accounts with their providers.
	ProvisioningAccounts(ctx context.Context) ([]identity.ProvisioningAccount, error)
	// ListUsersPage lists the accounts that match l by display name, then
	// id, behind l.After; up to l.Limit. Text matches part of a name or an
	// address, ignoring case.
	ListUsersPage(ctx context.Context, l UserListing) ([]identity.User, error)
	// SearchUsers lists up to limit enabled accounts the search
	// [Search.Matches], those whose name starts with its text first, then
	// by name.
	SearchUsers(ctx context.Context, search Search, limit int) ([]identity.User, error)
	// UpdatePreferences sets the fields change names, each on its own, so
	// concurrent changes to different fields both hold; an account without
	// preferences starts from identity.DefaultPreferences.
	UpdatePreferences(ctx context.Context, userID uuid.UUID, change PreferencesChange, at time.Time) (identity.Preferences, error)
	// ProfilesOf returns the profiles of those of ids that have one.
	ProfilesOf(ctx context.Context, ids []uuid.UUID) ([]identity.Profile, error)
	// ChangeProfile writes the fields of change that are set, Title to
	// EmailVisible, and leaves the others; DisplayName is SetDisplayName's.
	ChangeProfile(ctx context.Context, userID uuid.UUID, change ProfileChange, at time.Time) error
	// SetDisplayName renames an account; identity.ErrNotFound when it does
	// not exist.
	SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error
}

// Service shows people to each other and keeps what they say of
// themselves.
type Service struct {
	core   *identity.Service
	kernel identity.Kernel
	store  Store
}

// New shows people on core's Kernel and store, the core's store with the
// part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{core: core, kernel: core.Kernel(), store: store}
}
