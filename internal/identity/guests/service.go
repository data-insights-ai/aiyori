// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package guests is the access of guests (docs/explanation/guests.md), people from outside
// the organization in the channels they were invited to: when it ends, an
// admin extending it, the sweep disabling a guest whose time is up, and
// the channels a guest's invitation names, which chat adds it to. The
// invitation itself is invitations', accepting it accounts' and signon's.
// It is a part of identity's core on its Kernel.
package guests

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the guests' access.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// SetGuestExpiry sets when a guest's access ends; ErrNotFound for an
	// account that is no guest.
	SetGuestExpiry(ctx context.Context, userID uuid.UUID, at time.Time) error
	// ExpiredGuests lists up to ExpiredRound enabled guests whose access
	// ended by now, the longest ended first.
	ExpiredGuests(ctx context.Context, now time.Time) ([]uuid.UUID, error)
	// GuestChannels are the channels of the guest invitation the account
	// accepted last; ErrNotFound without one.
	GuestChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// Service governs the guests' access.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New governs guests on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
