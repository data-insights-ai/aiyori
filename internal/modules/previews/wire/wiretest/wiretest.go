// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the previews module built on previewstest's store: its
// real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/previewstest"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/wire"
)

// Module is the previews module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) previews.Store { return previewstest.NewStore() })
}
