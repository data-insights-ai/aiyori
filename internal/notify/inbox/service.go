// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package inbox is notify's part for what a person finds: the
// notification center, its read state, the inbox, and retention, export
// and erasure of notifications.
package inbox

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
