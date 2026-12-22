// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the assistant module's composition root
// (docs/adr/0018-feature-modules.md): it reads the module's settings
// (AI_*, SANDBOX_*, BROWSER_*, ASSISTANT_TASKS_INTERVAL), builds its sub-packages on their adapters
// in the api and in the work role, and returns what the module provides
// to the core. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Name is the module's name: its schema and fragment.
const Name = assistant.ModuleName

// Module is the AI assistants with their billing, skills,
// rules, feedback and sandbox runs; their runs call the connectors
// module (Needs).
func Module() module.Module { return On(postgresStores) }

// On is the module on the api's stores stores builds; wiretest passes
// in-memory ones. The work role keeps its own on the schema.
func On(stores APIStoresOf) module.Module {
	return module.Module{
		Name: Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(),
			Sealed: []module.Sealed{{Table: "assistant.keys", Column: "sealed", RowKey: "id", Key: module.AIKeysKey}}},
		Configure: func(env *module.Env) module.Build {
			keyAuditTargets(env)
			s := apiSettings(env)
			return func(core module.Core) (module.Provides, error) { return buildAPI(core, s, stores(core)) }
		},
		Work: func(env *module.Env) module.WorkBuild {
			keyAuditTargets(env)
			s := workSettings(env)
			return func(core module.Core) (module.Work, error) { return buildWork(core, s) }
		},
		// invocations: every answer is logged, admitted and closed there
		// (chat.Invocations, ADR 0040).
		Needs:    []string{memory.ModuleName, reminders.ModuleName, connectors.ModuleName, invocations.ModuleName},
		Switches: assistant.Switches,
		Commands: []module.Command{
			{Name: "sandbox-proxy", Usage: "the only way out of internet skills' sandboxes: public addresses only", Standalone: true, Run: standalone(sandboxProxy)},
			{
				Name: "docker-proxy", Usage: "the Docker API as OpenSandbox's servers may use it: their own sandboxes only",
				Standalone: true, Run: standalone(dockerProxy),
			},
		},
	}
}

// standalone runs a proxy, which reads its settings itself and takes no
// flags, with the logger alone (module.Command.Standalone).
func standalone(run func(*slog.Logger) error) func(context.Context, *module.Env, module.CommandCore, []string) error {
	return func(_ context.Context, _ *module.Env, core module.CommandCore, _ []string) error {
		return run(core.Logger)
	}
}

// others are the services of the modules the assistant calls through
// their root packages (Module.Needs): the channels' records and notes, the
// reminders its runs and event rules set, and the invocation log a run's
// cost is added to (docs/explanation/agents.md, "The invocation log").
type others struct {
	memories  *memory.Service
	reminders *reminders.Service
	spent     func(ctx context.Context, replyID uuid.UUID, cost float64) error
}

// othersOf takes them from what the core hands the build; without any of
// the modules' services the module fails.
func othersOf(core module.Core) (others, error) {
	invoked, err := module.Need[*invocations.Service](core, invocations.ModuleName)
	if err != nil {
		return others{}, err
	}
	memories, err := module.Need[*memory.Service](core, memory.ModuleName)
	if err != nil {
		return others{}, err
	}
	remind, err := module.Need[*reminders.Service](core, reminders.ModuleName)
	if err != nil {
		return others{}, err
	}
	return others{memories: memories, reminders: remind, spent: invoked.Spent}, nil
}
