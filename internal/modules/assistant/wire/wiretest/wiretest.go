// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest is the assistant module built on assistanttest's
// stores in the api: its real services and handlers for tests without a
// database. The work role stays on the schema, as no unit test runs it.
// Only internal/app/features/featurestest imports it
// (docs/adr/0018-feature-modules.md, "Enforcement").
package wiretest

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
)

// Module is the assistant module with its api's stores in memory, one set
// per build.
func Module() module.Module {
	return wire.On(func(module.Core) wire.APIStores {
		store, runs, grants, confirmations := assistanttest.NewStore(), assistanttest.NewRuns(), assistanttest.NewGrants(), assistanttest.NewHooks()
		sandboxes := assistanttest.NewSandboxes(confirmations)
		workspaces := assistanttest.NewWorkspaces()
		return wire.APIStores{
			Assistants: store, Runs: runs, Grants: grants, Settings: store, Previews: assistanttest.NewPreviews(grants),
			Skills: assistanttest.NewSkills(), Proposals: assistanttest.NewSkillProposals(),
			Billing: assistanttest.NewBillingStore(runs), Spend: assistanttest.NewSpend(),
			Hooks:    func(postgres.ResumeQueue) hooks.Store { return confirmations },
			Feedback: assistanttest.NewFeedback(runs, store), EventRules: assistanttest.NewEventRules(),
			Tasks: assistanttest.NewTasks(time.Now), Summaries: assistanttest.NewSummaries(),
			Workspaces: workspaces, Commands: sandboxes, Inputs: sandboxes, Outputs: sandboxes,
		}
	})
}
