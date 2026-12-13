// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the emoji module built on emojitest's store: its
// real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/wire"
)

// Module is the emoji module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) emoji.Store { return emojitest.NewStore() })
}
