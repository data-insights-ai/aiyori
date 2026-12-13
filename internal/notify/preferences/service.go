// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package preferences is notify's part for a person's settings: level,
// keywords, do not disturb by hand, conversation overrides and appearing
// offline.
package preferences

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
