// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package visitors is identity's demo mode (DEMO_MODE): the one-time
// visitors' accounts, their end and their forgetting, and the seed's
// personas with their keys. It is a part of identity's core on its Kernel;
// the root keeps demo mode's checks, which every part asks.
package visitors

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the demo accounts.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// AddDemoAccount marks an account as a demo account of kind.
	AddDemoAccount(ctx context.Context, userID uuid.UUID, kind identity.DemoKind, at time.Time) error
	// LockDemoAccounts holds, until the transaction ends, the lock under
	// which demo accounts are created.
	LockDemoAccounts(ctx context.Context) error
	// CountDemoVisitors counts the visitor accounts, erased ones not yet
	// forgotten included.
	CountDemoVisitors(ctx context.Context) (int, error)
	// EndedDemoVisitors lists the visitors with no session that is
	// unrevoked, unexpired at now and seen after liveSince.
	EndedDemoVisitors(ctx context.Context, now, liveSince time.Time) ([]uuid.UUID, error)
	// ForgetDemoVisitor deletes an erased visitor's account with its
	// groups, memberships and sign-on links; anything else stays.
	ForgetDemoVisitor(ctx context.Context, userID uuid.UUID) error
}

// Service starts, ends and forgets the demo's visits and keys its
// personas.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New runs the demo's visitors on core's Kernel and store, the core's
// store with the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
