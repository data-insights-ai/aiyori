// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package calls is the video calls a person starts from a conversation
// (/meet): the call created in their name with their own connection
// (internal/connections) and posted as a card (call.go), the slash
// command (commands.go), and following a call in a channel for its
// transcripts (follow.go). Connecting happens under Settings →
// Connectors (the connectors module).
package calls

import (
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
)

// Service creates the people's calls on the module's facade, with their
// connections.
type Service struct {
	*meetings.Service
	conns *connections.Service
}

// NewService returns the part on the module's facade and the connections.
func NewService(core *meetings.Service, conns *connections.Service) *Service {
	return &Service{Service: core, conns: conns}
}
