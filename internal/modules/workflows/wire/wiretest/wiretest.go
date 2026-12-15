// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the workflows module built on workflowstest's store:
// its real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// Module is the workflows module in memory.
func Module() module.Module {
	return wire.On(func(module.Core, *jobs.Queue) workflows.Store { return &workflowstest.Store{} })
}
