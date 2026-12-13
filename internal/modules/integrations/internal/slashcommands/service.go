// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package slashcommands holds the slash commands: the built-in ones, the
// commands an admin registers, which post to an outside service, and the
// menu and runs over them and the other modules' commands.
package slashcommands

import (
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// Service registers, lists and runs slash commands on the module's core
// and the ports it was built on.
type Service struct {
	*integrations.Service
	integrations.Ports
	// hooks sends a registered command's request as it delivers a webhook.
	hooks *webhooks.Service
}

// NewService returns the slash commands on the module's core, sending
// through the webhooks' signed delivery.
func NewService(core *integrations.Service, hooks *webhooks.Service) *Service {
	return &Service{Service: core, Ports: core.Ports(), hooks: hooks}
}
