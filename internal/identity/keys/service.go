// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package keys is a person's own API keys: issuing, listing and revoking
// them from a browser session. It is a part of identity's core on its
// Kernel; issuing and authenticating keys stay in the root, which service
// accounts, run keys and the demo's personas issue theirs through too.
package keys

import "github.com/data-insights-ai/aiyori/internal/identity"

// Store is identity's store: a person's keys need nothing beyond it.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
}

// Service keeps a person's own keys.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New keeps the keys on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
