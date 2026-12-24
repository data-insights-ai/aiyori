// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// What the operator and the other modules bound the workflows by.

// otherCommands are the names of the other modules' slash commands, the
// integrations' registered ones among them, which the menu lists before
// a workflow's; the built-in ones the service knows itself. The sources
// are bound late (Core.SlashCommands), so they are asked at each save.
func otherCommands(core module.Core) func(ctx context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		if core.SlashCommands == nil {
			return nil, nil
		}
		var out []string
		for _, src := range core.SlashCommands() {
			if _, own := src.(runs.Commands); own {
				continue
			}
			names, err := src.Names(ctx)
			if err != nil {
				return nil, err
			}
			out = append(out, names...)
		}
		return out, nil
	}
}

// loadCeilings reads the operator's ceilings on the policy's limits
// (docs/explanation/workflows.md, "Limits"): they protect the server, and no policy passes them.
// The shortest interval's is a floor no policy goes below.
func loadCeilings(env *module.Env) workflows.Limits {
	d := workflows.DefaultCeilings
	c := workflows.Limits{
		WorkflowsPerChannel: env.PositiveInt("WORKFLOWS_MAX_PER_CHANNEL", d.WorkflowsPerChannel),
		RunsPerHour:         env.PositiveInt("WORKFLOWS_MAX_RUNS_PER_HOUR", d.RunsPerHour),
		RunsAtOnce:          env.PositiveInt("WORKFLOWS_MAX_RUNS_AT_ONCE", d.RunsAtOnce),
		FailuresBeforePause: env.PositiveInt("WORKFLOWS_MAX_FAILURES_BEFORE_PAUSE", d.FailuresBeforePause),
		RunDepth:            env.PositiveInt("WORKFLOWS_MAX_RUN_DEPTH", d.RunDepth),
		StepsPerDefinition:  env.PositiveInt("WORKFLOWS_MAX_STEPS", d.StepsPerDefinition),
		BranchesPerParallel: env.PositiveInt("WORKFLOWS_MAX_BRANCHES", d.BranchesPerParallel),
		MinIntervalMinutes:  env.PositiveInt("WORKFLOWS_MIN_INTERVAL_MINUTES", d.MinIntervalMinutes),
		DataPerRun:          env.PositiveInt("WORKFLOWS_MAX_DATA_PER_RUN", d.DataPerRun),
	}
	if err := c.CheckCeilings(); err != nil {
		env.Fail(err)
	}
	return c
}

// callSettled wakes the step whose connector's call ended or asks.
func callSettled(r *runs.Service) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		id, err := connectors.SettledCall(payload)
		if err != nil {
			return fmt.Errorf("%s: %w", connectors.CallSettled, err)
		}
		return r.Delivered(ctx, id)
	}
}
