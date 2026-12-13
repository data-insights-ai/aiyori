// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest builds the drafts module on its in-memory store, for
// the module list of the app's tests (internal/app/features/featurestest).
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/wire"
)

// Module is the drafts module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) drafts.Store { return draftstest.NewStore() })
}
