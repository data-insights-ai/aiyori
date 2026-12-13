// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the meetings module built on meetingstest's store
// and rho-kit's in-memory sign-in states: its real service and handlers
// for tests without a database. Only internal/app/features/featurestest
// imports it (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/wire"
)

// Module is the meetings module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) meetings.Store { return meetingstest.NewStore() },
		func(module.Core) oauth2.StateStore { return oauth2.NewMemoryStateStore() })
}
