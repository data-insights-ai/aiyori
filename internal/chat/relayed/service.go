// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package relayed

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
)

// Service is the relayed copies of a shared channel.
type Service struct {
	k        chat.Kernel
	store    Store
	messages *messages.Service
}

// New builds the relayed copies on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store, messages: messages.New(core, store)}
}
