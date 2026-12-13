// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package passkeys is identity's part for the passkeys a person keeps:
// their list, and removing one of a lost or replaced device, by the
// person or an admin, with the sessions it started. Creating a passkey
// and signing in with it are the accounts part's.
package passkeys

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is what removing a passkey needs beside identity.Store;
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// EndPasskeySessions ends the live sessions a passkey started and
	// returns them.
	// LockPasskey holds one of an account's passkeys until the
	// transaction ends; ErrNotFound when it has none with the id. A
	// sign-in with it that is still running commits first.
	LockPasskey(ctx context.Context, id, userID uuid.UUID) error
	EndPasskeySessions(ctx context.Context, passkeyID uuid.UUID, at time.Time) ([]identity.Session, error)
	// DeletePasskey removes one of an account's passkeys; ErrNotFound when
	// it has none with the id.
	DeletePasskey(ctx context.Context, id, userID uuid.UUID) error
}

// Service is the part on identity's Kernel.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New builds the part on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
