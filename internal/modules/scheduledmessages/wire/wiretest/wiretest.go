// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the scheduled messages module built on scheduledmessagestest's store:
// its real service and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire"
)

// Module is the scheduled messages module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) scheduledmessages.Store { return scheduledmessagestest.NewStore(time.Now) })
}
