// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest/contract"
)

func TestTheFakesHoldTheStoreContracts(t *testing.T) {
	contract.Run(t, func(*testing.T) contract.Stores {
		grants, runs, hooks, store := assistanttest.NewGrants(), assistanttest.NewRuns(), assistanttest.NewHooks(), assistanttest.NewStore()
		runs.Decisions = hooks
		return contract.Stores{
			Assistants: store, Runs: runs, Grants: grants, Previews: assistanttest.NewPreviews(grants),
			Skills: assistanttest.NewSkills(), Proposals: assistanttest.NewSkillProposals(), Billing: assistanttest.NewBillingStore(runs),
			Hooks: hooks, TrustUses: hooks, Confirmations: hooks, Feedback: assistanttest.NewFeedback(runs, store),
			EventRules: assistanttest.NewEventRules(), Tasks: assistanttest.NewTasks(time.Now), Summaries: assistanttest.NewSummaries(),
			Workspaces: assistanttest.NewWorkspaces(), Sandboxes: assistanttest.NewSandboxes(hooks),
		}
	})
}
