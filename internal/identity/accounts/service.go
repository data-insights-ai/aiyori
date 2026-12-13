// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package accounts is how people get in and how admins govern their
// access: registration with an invitation, passkey sign-in, roles, and
// disabling and enabling accounts. It is a part of identity's core on its
// Kernel and composes the transactions that span parts: a registration
// creates the account, uses up the invitation (invitations) and starts the
// session (sessions) at once; a role change or disabling an admin runs
// with the admins locked, so one admin always remains.
package accounts

import (
	"context"
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store: an account's ways in and its access need
// nothing beyond it. internal/identity/postgres implements it.
type Store interface {
	identity.Store
}

// Service lets people in and admins govern their access.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New lets people in on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}

// take returns the ceremony of id if it is of kind. A missing or foreign
// ceremony is the person's problem (identity.ErrCeremonyFailed); a failing store is
// not, and goes up as it is.
func (s *Service) take(ctx context.Context, id string, kind identity.CeremonyKind) (identity.Ceremony, error) {
	c, err := s.kernel.Ceremonies().Take(ctx, id)
	if errors.Is(err, identity.ErrCeremonyFailed) {
		return identity.Ceremony{}, err
	}
	if err != nil {
		return identity.Ceremony{}, fmt.Errorf("take ceremony: %w", err)
	}
	if c.Kind != kind {
		return identity.Ceremony{}, identity.ErrCeremonyFailed
	}
	return c, nil
}
