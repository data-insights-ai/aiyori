// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package features is the module list (docs/adr/0018-feature-modules.md):
// one line per module, in the order the core asks them. Adding a module
// is adding its line. A build leaves a module out by removing its line,
// its directory and its contract fragment together (api.Assemble refuses
// a fragment without its module); an installation switches a module off
// by the module's own setting (demo follows DEMO_MODE).
package features

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	agents "github.com/data-insights-ai/aiyori/internal/modules/agents/wire"
	assistant "github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
	connectors "github.com/data-insights-ai/aiyori/internal/modules/connectors/wire"
	datasets "github.com/data-insights-ai/aiyori/internal/modules/datasets/wire"
	delivery "github.com/data-insights-ai/aiyori/internal/modules/delivery/wire"
	demo "github.com/data-insights-ai/aiyori/internal/modules/demo/wire"
	dictation "github.com/data-insights-ai/aiyori/internal/modules/dictation/wire"
	documents "github.com/data-insights-ai/aiyori/internal/modules/documents/wire"
	drafts "github.com/data-insights-ai/aiyori/internal/modules/drafts/wire"
	emoji "github.com/data-insights-ai/aiyori/internal/modules/emoji/wire"
	encryption "github.com/data-insights-ai/aiyori/internal/modules/encryption/wire"
	gifs "github.com/data-insights-ai/aiyori/internal/modules/gifs/wire"
	google "github.com/data-insights-ai/aiyori/internal/modules/google/wire"
	groups "github.com/data-insights-ai/aiyori/internal/modules/groups/wire"
	holds "github.com/data-insights-ai/aiyori/internal/modules/holds/wire"
	imports "github.com/data-insights-ai/aiyori/internal/modules/imports/wire"
	integrations "github.com/data-insights-ai/aiyori/internal/modules/integrations/wire"
	invocations "github.com/data-insights-ai/aiyori/internal/modules/invocations/wire"
	mcp "github.com/data-insights-ai/aiyori/internal/modules/mcp/wire"
	meetings "github.com/data-insights-ai/aiyori/internal/modules/meetings/wire"
	memory "github.com/data-insights-ai/aiyori/internal/modules/memory/wire"
	previews "github.com/data-insights-ai/aiyori/internal/modules/previews/wire"
	reminders "github.com/data-insights-ai/aiyori/internal/modules/reminders/wire"
	scanning "github.com/data-insights-ai/aiyori/internal/modules/scanning/wire"
	scheduledmessages "github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire"
	scim "github.com/data-insights-ai/aiyori/internal/modules/scim/wire"
	shares "github.com/data-insights-ai/aiyori/internal/modules/shares/wire"
	templates "github.com/data-insights-ai/aiyori/internal/modules/templates/wire"
	workflows "github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
)

// List returns the modules.
func List() []module.Module {
	return []module.Module{
		drafts.Module(),
		reminders.Module(),
		scheduledmessages.Module(),
		memory.Module(),
		// Before assistant and integrations, whose agents it logs and limits.
		invocations.Module(),
		assistant.Module(),
		// After assistant: its first migration copies and freezes the
		// assistant schema's old connector tables, which must exist by then,
		// on a new database as on an upgraded one (migrations.Sets).
		connectors.Module(),
		emoji.Module(),
		imports.Module(),
		previews.Module(),
		groups.Module(),
		scim.Module(),
		demo.Module(),
		delivery.Module(),
		integrations.Module(),
		gifs.Module(),
		dictation.Module(),
		scanning.Module(),
		meetings.Module(),
		google.Module(),
		shares.Module(),
		holds.Module(),
		encryption.Module(),
		datasets.Module(),
		workflows.Module(),
		templates.Module(),
		documents.Module(),
		agents.Module(),
		mcp.Module(),
	}
}

// MailFirstAdmin mails the first admin's invitation through delivery's
// mail server, for `aiyori invite -once -mail` (ADR 0034): the operator's
// command reaches the module only through this list.
var MailFirstAdmin = delivery.MailFirstAdmin
