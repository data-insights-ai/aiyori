// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest builds the reminders module on its in-memory store, for
// the module list of the app's tests (internal/app/features/featurestest).
package wiretest

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/wire"
)

// Module is the reminders module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) reminders.Store { return reminderstest.NewStore(time.Now) })
}
