// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the integrations module built on integrationstest's
// store: its real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// Module is the integrations module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) integrations.Store { return integrationstest.NewStore() })
}

// Needing is core with what the module needs built in memory: the
// invocations module's service, which it hands its webhooks to.
func Needing(core module.Core) module.Core {
	core.Needed = map[string]any{invocations.ModuleName: invocations.NewService(invocations.Ports{Store: invocationstest.NewStore()})}
	return core
}
