// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the gifs module built on gifstest's store: its real
// service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/gifstest"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/wire"
)

// Module is the gifs module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) gifs.Store { return &gifstest.Store{} })
}
