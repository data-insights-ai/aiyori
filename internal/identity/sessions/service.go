// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package sessions is a person's own sessions: the device list, signing
// out and ending sessions. It is a part of identity's core on its Kernel;
// starting a session and authenticating one stay in the root, whose
// registration, sign-in and sign-on transactions start them.
package sessions

import "github.com/data-insights-ai/aiyori/internal/identity"

// Store is identity's store. internal/identity/postgres implements it.
type Store interface {
	identity.Store
}

// Service lists and ends a person's sessions.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New keeps the sessions on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
