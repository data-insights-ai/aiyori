// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// The store implements the visitors' port.
var _ visitors.Store = (*Store)(nil)

// DemoAccountIDs implements identity.Store.
func (s *Store) DemoAccountIDs(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).DemoAccountIDs(ctx)
}

// AddDemoAccount implements identity.Store.
func (s *Store) AddDemoAccount(ctx context.Context, userID uuid.UUID, kind identity.DemoKind, at time.Time) error {
	return s.q(ctx).AddDemoAccount(ctx, gen.AddDemoAccountParams{UserID: userID, Kind: string(kind), CreatedAt: at})
}

// LockDemoAccounts implements identity.Store: a transaction-level advisory
// lock, so concurrent visits respect the visitor cap and the personas are
// created once.
func (s *Store) LockDemoAccounts(ctx context.Context) error {
	return s.q(ctx).LockDemoAccounts(ctx)
}

// AnyAccount implements identity.Store.
func (s *Store) AnyAccount(ctx context.Context) (bool, error) {
	return s.q(ctx).AnyAccount(ctx)
}

// CountDemoVisitors implements identity.Store.
func (s *Store) CountDemoVisitors(ctx context.Context) (int, error) {
	n, err := s.q(ctx).CountDemoVisitors(ctx)
	return int(n), err
}

// EndedDemoVisitors implements identity.Store.
func (s *Store) EndedDemoVisitors(ctx context.Context, now, liveSince time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).EndedDemoVisitors(ctx, gen.EndedDemoVisitorsParams{Now: now, LiveSince: liveSince})
}

// ForgetDemoVisitor implements identity.Store through the schema owner's
// identity.forget_demo_visitor, since the app login deletes no account.
func (s *Store) ForgetDemoVisitor(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).ForgetDemoVisitor(ctx, userID)
}
