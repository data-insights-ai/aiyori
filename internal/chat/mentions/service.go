// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mentions is who a text mentions: the tokens it counts
// (<@id>, <@group:id>, <@channel>, <@here>), the people they reach in a
// channel, the broadcasts a caller may send, and recording a message's
// mentions in the transaction that posts or edits it (Set). Its text
// helpers escape and replace the tokens. It builds on chat's kernel
// (chat.Kernel).
package mentions

import "github.com/data-insights-ai/aiyori/internal/chat"

// Service reads who a text mentions.
type Service struct {
	k     chat.Kernel
	store chat.Store
}

// New builds the mentions on chat's core and store.
func New(core *chat.Service, store chat.Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
