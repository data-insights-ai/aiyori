// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the dictation module built on dictationtest's
// store: its real service and handlers for tests without a database.
// Only internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/dictationtest"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/wire"
)

// Module is the dictation module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) dictation.Store { return &dictationtest.Store{} })
}
