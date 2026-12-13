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
)

// Module is the integrations module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) integrations.Store { return integrationstest.NewStore() })
}
