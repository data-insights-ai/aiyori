// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package externalagents is identity's accounts that are not people: the
// service accounts of scripts and integrations with their keys, the
// assistants' accounts, and the keys of a script's run (docs/explanation/agent-tools.md). It is
// a part of identity's core on its Kernel; the accounts and keys are the
// root's, which disables and erases them.
package externalagents

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the assistants' profiles and the run
// keys. internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// SetAssistantProfile changes an assistant's name and initials;
	// identity.ErrNotFound when id is no assistant.
	SetAssistantProfile(ctx context.Context, id uuid.UUID, displayName, initials string) error
	// SetDisplayName renames an account; identity.ErrNotFound when id is
	// none.
	SetDisplayName(ctx context.Context, userID uuid.UUID, name string) error
	// DeleteRunKey deletes the key of a script's run and returns it;
	// identity.ErrNotFound when the run has none.
	DeleteRunKey(ctx context.Context, runID uuid.UUID) (identity.APIKey, error)
	// DeleteExpiredRunKeys deletes the run keys that expired by now and
	// returns them.
	DeleteExpiredRunKeys(ctx context.Context, now time.Time) ([]identity.APIKey, error)
	// ProvisioningAccountOf is the provisioning connection accountID
	// calls for; identity.ErrNotFound when it is none.
	ProvisioningAccountOf(ctx context.Context, accountID uuid.UUID) (identity.ProvisioningAccount, error)
	// ProvisioningAccountsAmong and KeylessAmong are the provisioning
	// connections and the keyless accounts among ids, in no order: one
	// query each for a list of accounts.
	ProvisioningAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]identity.ProvisioningAccount, error)
	KeylessAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Service creates and manages the accounts that are not people.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New manages the accounts on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
