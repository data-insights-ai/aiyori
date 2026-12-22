// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package emergency is identity's part for the emergency accounts (docs/explanation/sign-on.md): the one or two admins who keep their passkeys while the
// workspace is "SSO only", so a broken provider locks nobody out, and
// what turning it on, or a change under it, takes from everyone else.
package emergency

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is what naming the emergency accounts needs beside
// identity.Store; internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// SetEmergencyAccounts replaces the list.
	SetEmergencyAccounts(ctx context.Context, ids []uuid.UUID, at time.Time) error
	// SSOOnlyEffect counts what turning "SSO only" on would end at now.
	SSOOnlyEffect(ctx context.Context, now time.Time) (Effect, error)
}

// Effect is what turning "SSO only" on would end: the live passkey
// sessions, the passkeys and the pending invitations of everyone but the
// emergency accounts and guests (TurnOn); and the enabled members it
// leaves with no way in, a passkey and no link, whom an admin then sends
// a recovery invitation.
type Effect struct {
	Sessions, Passkeys, Invitations, UnlinkedMembers int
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
