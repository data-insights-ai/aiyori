// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package featurestest is the module list for tests without a database
// (docs/adr/0018-feature-modules.md, "Enforcement"): the
// list of internal/app/features, in its order, with each module that has
// a wire/wiretest built from it (its real service and handlers on its own
// fake store), the others as they are. It is the only package that
// imports a wiretest.
package featurestest

import (
	"slices"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/module"
	assistant "github.com/data-insights-ai/aiyori/internal/modules/assistant/wire/wiretest"
	connectors "github.com/data-insights-ai/aiyori/internal/modules/connectors/wire/wiretest"
	datasets "github.com/data-insights-ai/aiyori/internal/modules/datasets/wire/wiretest"
	delivery "github.com/data-insights-ai/aiyori/internal/modules/delivery/wire/wiretest"
	dictation "github.com/data-insights-ai/aiyori/internal/modules/dictation/wire/wiretest"
	documents "github.com/data-insights-ai/aiyori/internal/modules/documents/wire/wiretest"
	drafts "github.com/data-insights-ai/aiyori/internal/modules/drafts/wire/wiretest"
	emoji "github.com/data-insights-ai/aiyori/internal/modules/emoji/wire/wiretest"
	encryption "github.com/data-insights-ai/aiyori/internal/modules/encryption/wire/wiretest"
	gifs "github.com/data-insights-ai/aiyori/internal/modules/gifs/wire/wiretest"
	groups "github.com/data-insights-ai/aiyori/internal/modules/groups/wire/wiretest"
	holds "github.com/data-insights-ai/aiyori/internal/modules/holds/wire/wiretest"
	imports "github.com/data-insights-ai/aiyori/internal/modules/imports/wire/wiretest"
	integrations "github.com/data-insights-ai/aiyori/internal/modules/integrations/wire/wiretest"
	invocations "github.com/data-insights-ai/aiyori/internal/modules/invocations/wire/wiretest"
	meetings "github.com/data-insights-ai/aiyori/internal/modules/meetings/wire/wiretest"
	memory "github.com/data-insights-ai/aiyori/internal/modules/memory/wire/wiretest"
	previews "github.com/data-insights-ai/aiyori/internal/modules/previews/wire/wiretest"
	reminders "github.com/data-insights-ai/aiyori/internal/modules/reminders/wire/wiretest"
	scanning "github.com/data-insights-ai/aiyori/internal/modules/scanning/wire/wiretest"
	scheduledmessages "github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire/wiretest"
	shares "github.com/data-insights-ai/aiyori/internal/modules/shares/wire/wiretest"
	templates "github.com/data-insights-ai/aiyori/internal/modules/templates/wire/wiretest"
	workflows "github.com/data-insights-ai/aiyori/internal/modules/workflows/wire/wiretest"
)

// inMemory are the modules that keep their data in memory here.
func inMemory() []module.Module {
	return []module.Module{
		previews.Module(),
		groups.Module(),
		delivery.Module(),
		emoji.Module(),
		memory.Module(),
		drafts.Module(),
		reminders.Module(),
		scheduledmessages.Module(),
		integrations.Module(),
		gifs.Module(),
		dictation.Module(),
		scanning.Module(),
		meetings.Module(),
		shares.Module(),
		holds.Module(),
		invocations.Module(),
		encryption.Module(),
		datasets.Module(),
		connectors.Module(),
		imports.Module(),
		assistant.Module(),
		workflows.Module(),
		templates.Module(),
		documents.Module(),
	}
}

// List returns the module list with the in-memory modules in place.
func List() []module.Module { return replaced(features.List(), inMemory()) }

// replaced puts each of fakes in place of the module of its name. A fake
// that names no module panics: a renamed or removed module would
// otherwise leave its tests on the real build without a word.
func replaced(list, fakes []module.Module) []module.Module {
	for _, m := range fakes {
		i := slices.IndexFunc(list, func(l module.Module) bool { return l.Name == m.Name })
		if i < 0 {
			panic("featurestest: " + m.Name + " replaces no module of the list")
		}
		list[i] = m
	}
	return list
}

// IncomingWebhook stores an incoming webhook as release 0.4.9 created it
// (integrations' wiretest.IncomingWebhook): no operation creates one
// since 0.5.0, but its URL still takes posts.
var IncomingWebhook = integrations.IncomingWebhook
