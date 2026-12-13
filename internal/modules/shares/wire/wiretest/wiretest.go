// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the shares module built on sharestest's store: its
// real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/wire"
)

// Module is the shares module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) shares.Store { return sharestest.NewStore() })
}
