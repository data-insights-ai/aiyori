// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package records is what identity keeps of a person for compliance and
// imports: the export of an account's data and its ways in, the erasure
// of an account and of access that ended (ADR 0016), and the people and bots an import brings. It
// is a part of identity's core on its Kernel; compliance asks it with
// the root.
package records

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the erasure of accounts.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// EraseUser ends the account at at (Service.EraseAccount): it deletes
	// its passkeys, sessions, API keys, profile, preferences and the
	// invitations to its address, disables the assistants it owns and makes
	// them the organization's (their ids are returned), and leaves the
	// account disabled without address or name, hidden from every lookup
	// as if it did not exist.
	EraseUser(ctx context.Context, id uuid.UUID, at time.Time) ([]uuid.UUID, error)
	// Erased reports whether id is an account EraseUser ended.
	Erased(ctx context.Context, id uuid.UUID) (bool, error)
	// ErasedIDs lists the accounts EraseUser ended.
	ErasedIDs(ctx context.Context) ([]uuid.UUID, error)
	// ErasedIDsAfter lists up to limit of them by id after the cursor.
	ErasedIDsAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// DeleteEndedAccess deletes at most limit each of the sessions, API
	// keys and invitations that ended by before, and of the sessions last
	// used by idleBefore, and returns how many it deleted. An invitation
	// ends when it is accepted, revoked or expires; the ones a guest
	// accepted stay while they are one, as they name its channels
	// (GuestChannels).
	DeleteEndedAccess(ctx context.Context, before, idleBefore time.Time, limit int) (int, error)
}

// Service exports, erases and imports accounts.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New keeps the records on core's Kernel and store, the core's store with
// the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
