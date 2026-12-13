// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package fanout is notify's part that turns a producer's request into
// notifications in one transaction: recipients, reachability, silencing,
// keywords, storing and telling.
package fanout

import "github.com/data-insights-ai/aiyori/internal/notify"

// Service is the part on notify's Kernel.
type Service struct {
	kernel notify.Kernel
	store  Store
}

// New builds the part on core's Kernel and store.
func New(core *notify.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}
