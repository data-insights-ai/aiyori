// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package importing brings channels, members, messages, threads,
// reactions, pins and files from another chat (the imports module) into
// chat, keeping their ids and times, and moves read positions over the
// imported history once an import ends. It builds on chat's kernel
// (chat.Kernel).
package importing

import "github.com/data-insights-ai/aiyori/internal/chat"

// Service is what an import does in chat. It acts for the import, not
// for a caller: the imports module checks who may import.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds importing on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
