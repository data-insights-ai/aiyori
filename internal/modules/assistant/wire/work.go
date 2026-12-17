// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/module"
	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/runfiles"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// workSettings reads what the work role needs: the provider, the limits
// and the fallback key it pays with, and where scripts run.
func workSettings(env *module.Env) settings {
	return settings{ai: loadAIConfig(env, true), sandbox: loadSandboxConfig(env), workspace: loadWorkspaceConfig(env)}
}

// buildWork builds what the work role runs: the answers of assistants,
// observers and slash commands with the sweeps of those left open, the
// connectors' long jobs, skills' scripts, evaluations and the
// workspace search's embeddings, and the announcement of the fallback key.
// It posts no person's message, searches nothing and follows no workspace
// rule, so the work login reads no group and no workspace setting; a
// command reads as its caller. An observer opens its answer, enqueued on
// this role's own client (queue).
func buildWork(core module.Core, s settings) (module.Work, error) {
	o, err := othersOf(core)
	if err != nil {
		return module.Work{}, err
	}
	if err := s.ai.open(demoOf(core)); err != nil {
		return module.Work{}, err
	}
	inputs, err := runfiles.NewClient(s.sandbox.inputsURL, core.WorkTLS)
	if err != nil {
		return module.Work{}, err
	}
	if core.PublicURL != nil {
		s.sandbox.publicURL = core.PublicURL.String()
	}
	s.ai.slots = runSlots(core.Redis, s.ai, core.Logger)
	s.ai.slots.HoldWhile(runsHeld(core))
	s.ai.runs = workRuns(core.Pool, core.Events, core.Accounts(), core.Logger)
	queue := newJobQueue()
	later := newTasks(core, postgres.NewTasks(core.Pool, core.Events))
	spend := assistantredis.NewSpend(core.Redis, assistantredis.Prefix)
	bills := newBilling(postgres.NewBilling(core.Pool), spend, core.Redis, core.AIKeys, s.ai, chatsOf(core), core.Audit, core.Logger, changesTold{})
	runtime, err := workConnectors(core, core.Pool, core.Events, s.ai, core.Chat, core.Accounts(), bills, core.Audit)
	if err != nil {
		return module.Work{}, err
	}
	conns := runs.ConnectorsOf(switchedConnectors{ConnectorRuntime: runtime, on: connectorsOn(core)})
	workspace := newWorkspace(core.Pool, core.Redis, s.ai, chatsOf(core), core.Accounts(), bills, core.Logger)
	guide, err := newHandbook()
	if err != nil {
		return module.Work{}, err
	}
	modules := moduleTools(inputs)
	fetcher, searcher, err := s.workspace.webTools(core, s.ai.provider)
	if err != nil {
		return module.Work{}, err
	}
	files := s.workspace.workClient(inputs)
	answerer := newAnswerer(core.Pool, core.Events, s.ai, chatsOf(core), core.Accounts(), bills, core.Audit, conns, s.sandbox.runs(core.Pool, queue), s.sandbox,
		laterPorts{reminders: o.reminders, tasks: later, queue: queue, memories: o.memories, workspace: workspace, handbook: guide, modules: modules,
			files: workspaceOf(files), fetcher: fetcher, searcher: searcher, on: partsOn(core), spent: spentOf(core)}, core.Logger)
	longJobs := newLongJobs(core.Pool, core.Events, later, conns, chatsOf(core), core.Accounts(), core.Audit)
	cmds := newCommandWorker(core.Pool, core.Redis, core.Events, s.ai, chatsOf(core), core.Accounts(), bills, core.Audit, conns,
		laterPorts{memories: o.memories, workspace: workspace, handbook: guide, modules: modules}, core.Logger)
	evaluator := newEvaluator(core.Pool, core.Events, s.ai, core.Accounts(), bills, core.Logger)
	core.Background("fallback-announce", announceFallback(core.Redis, s.ai, core.Logger))
	return module.Work{
		Register: func(r *periodic.Registry) {
			registerAnswering(r, core.Pool, s.ai, queue, answerer, cmds, longJobs, core.ChatParts.Answers)
			s.sandbox.startScripts(r, core.Pool, queue, chatsOf(core), runSkills(core.Pool), runRules(core.Pool, core.Events), core.Audit, inputs, s.ai.stops,
				commandWorkspaces(files), s.workspace.bounds.MaxBytes)
			addEvaluations(r, evaluator)
			addWorkspace(r, workspace)
		},
		// The sweep also deletes the decided confirmations at their time.
		Cleanups: []string{answerjobs.SweepName},
		Use:      func(client *river.Client[pgx.Tx]) { queue.Use(client) },
		Ports:    module.Ports{Answers: queue},
	}, nil
}

// moduleTools are the other modules' tools through the api's internal
// port, where inputs reach it; none without it.
func moduleTools(inputs *runfiles.Client) tools.ModuleTools {
	if c := moduletools.NewClient(inputs.Internal()); c != nil {
		return c
	}
	return nil
}

// spentOf records a run's cost on its invocation in the invocations
// module's work (ADR 0040, "The invocation log"); nothing without it.
func spentOf(core module.Core) func(context.Context, uuid.UUID, float64) error {
	if s, ok := core.Needed[invocations.ModuleName].(*invocations.Service); ok && s != nil {
		return s.Spent
	}
	return nil
}
