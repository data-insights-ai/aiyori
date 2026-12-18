// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the templates module built on templatestest's
// store: its real services and handlers for tests without a database.
// Only internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/wire"
)

// Module is the templates module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) applying.Store { return &templatestest.Store{} })
}
