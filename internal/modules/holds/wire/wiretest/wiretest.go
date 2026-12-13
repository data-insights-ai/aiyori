// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the holds module built on holdstest's stores: its
// real services and handlers for tests without a database. Only
// internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/wire"
)

// Module is the holds module in memory; its exports are queued, never run.
func Module() module.Module {
	return wire.On(func(module.Core, postgres.Queue) wire.StoreSet {
		store, exports := holdstest.New()
		return wire.StoreSet{Holds: store, Exports: exports, Members: &holdstest.MemberStore{}}
	})
}
