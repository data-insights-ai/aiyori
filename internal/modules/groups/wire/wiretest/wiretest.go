// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the groups module built on groupstest's store: its
// real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/wire"
)

// Module is the groups module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) groups.Store { return groupstest.NewStore() })
}
