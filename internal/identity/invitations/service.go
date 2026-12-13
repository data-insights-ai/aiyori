// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package invitations is how people are invited: one invitation or many
// from a session, and the operator's first one (`aiyori invite`). It is a
// part of identity's core on its Kernel; accepting an invitation belongs
// to the root's registration and sign-on, whose transactions create the
// account and its session with it.
package invitations

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the issuing of invitations.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// InsertInvite stores i; identity.ErrPendingInvite when its address
	// has a pending invitation.
	InsertInvite(ctx context.Context, i identity.Invite) error
	// RevokePendingInvites revokes the invitations of email that are
	// neither accepted nor revoked; RevokeExpiredInvites those of them that
	// expired by at.
	RevokePendingInvites(ctx context.Context, email string, at time.Time) error
	RevokeExpiredInvites(ctx context.Context, email string, at time.Time) error
	// ManagedAccount is how an identity provider manages the account;
	// identity.ErrNotFound when none does.
	ManagedAccount(ctx context.Context, userID uuid.UUID) (identity.Managed, error)
	// EmailConfirmed reports whether the person redeemed a link mailed to
	// the account's address, since an identity provider last changed it.
	EmailConfirmed(ctx context.Context, userID uuid.UUID) (bool, error)
	// GuestChannels are the channels of the guest invitation the account
	// accepted last; identity.ErrNotFound when it accepted none.
	GuestChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// Service issues invitations.
type Service struct {
	core   *identity.Service
	kernel identity.Kernel
	store  Store
}

// New issues invitations on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{core: core, kernel: core.Kernel(), store: store}
}
