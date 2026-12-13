// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the memory module built on memorytest's store: its
// real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/wire"
)

// Module is the memory module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) memory.Store { return memorytest.NewStore() })
}
