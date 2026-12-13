// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the imports module built on importstest's store:
// its real service and handlers for tests without a database; a run's
// steps are queued in the store, never worked. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/wire"
)

// Module is the imports module in memory; the api and the work role share
// its store, as they share the schema.
func Module() module.Module {
	store := importstest.NewStore()
	return wire.On(func(module.Core, postgres.Queue) wire.StoreSet {
		return wire.StoreSet{Imports: store, People: store.People()}
	})
}
