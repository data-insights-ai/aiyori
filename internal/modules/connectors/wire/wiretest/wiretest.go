// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the connectors module built on connectorstest's
// store and rho-kit's in-memory sign-in states: its real service, runtime
// and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/wire"
)

// Module is the connectors module in memory; the api and the work role
// share its store, as they share the schema.
func Module() module.Module {
	store := connectorstest.NewConnectors()
	return wire.On(func(module.Core) connectors.Store { return store },
		func(module.Core) oauth2.StateStore { return oauth2.NewMemoryStateStore() })
}
