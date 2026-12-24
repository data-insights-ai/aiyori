// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep"
	upkeepjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// newUpkeep starts the channels' upkeep in the api for the workflows
// module (module.Provides.Upkeep).
func newUpkeep(core module.Core, st APIStores, cfg aiConfig, bills *billing.Service, queue *jobQueue) *upkeep.Starter {
	return upkeep.NewStarter(upkeep.StartPorts{
		Settings: st.Assistants, Models: cfg.provider, Billing: bills, Runs: st.Runs, Grants: st.Grants, Digests: st.Summaries, Queue: queue, Chat: chatsOf(core),
	}, cfg.limits)
}

// newKeeper does the upkeep in the work role, in the answers' slots.
func newKeeper(core module.Core, cfg aiConfig, bills runs.Billing, record *memory.Service, modules tools.ModuleTools) *upkeep.Keeper {
	return upkeep.NewKeeper(upkeep.KeeperPorts{
		Store: cfg.runs, Runs: cfg.runs, Models: cfg.provider, Billing: bills, Callers: core.Accounts(), Writer: cfg.provider,
		Chat: chatsOf(core), People: core.Accounts(), Memory: record, ModuleTools: modules, Hooks: runRules(core.Pool, core.Events),
		Digests: postgres.NewSummaries(core.Pool, nil), Audit: core.Audit, Slots: cfg.slots, Log: core.Logger,
	}, cfg.limits)
}

// addUpkeep works the upkeep on the answers' queue.
func addUpkeep(r *periodic.Registry, k *upkeep.Keeper) {
	periodic.AddWorker(r, upkeepjobs.NewWorker(k, busyWait))
}
