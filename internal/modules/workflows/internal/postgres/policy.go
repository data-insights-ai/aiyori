// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// Policy implements workflows.Store.
func (s *Store) Policy(ctx context.Context) (workflows.Policy, error) {
	rows, err := s.q(ctx).Policy(ctx)
	if err != nil || len(rows) == 0 {
		return workflows.DefaultPolicy(), err
	}
	r := rows[0]
	return workflows.Policy{
		Version: int(r.Version), Creators: workflows.Creators(r.Creators), StepKinds: r.StepKinds,
		Limits: workflows.Limits{
			WorkflowsPerChannel: int(r.WorkflowsPerChannel), RunsPerHour: int(r.RunsPerHour), RunsAtOnce: int(r.RunsAtOnce),
			FailuresBeforePause: int(r.FailuresBeforePause), RunDepth: int(r.RunDepth), StepsPerDefinition: int(r.StepsPerDefinition),
			BranchesPerParallel: int(r.BranchesPerParallel), MinIntervalMinutes: int(r.MinIntervalMinutes), DataPerRun: int(r.DataPerRun),
		},
		RetentionDays: int(r.RetentionDays), UpdatedBy: orZero(r.UpdatedBy), UpdatedAt: r.UpdatedAt,
		PersonWorkflows: r.PersonWorkflows, WorkflowsPerPerson: int(r.WorkflowsPerPerson),
	}, nil
}

// SetPolicy implements workflows.Store: the first policy is inserted
// only from version 0, a later one updated only from the version it
// read, under the row's lock.
func (s *Store) SetPolicy(ctx context.Context, p workflows.Policy, from int) error {
	in := gen.InsertPolicyParams{
		Version: safecast.IntToInt32(p.Version), Creators: string(p.Creators), StepKinds: p.StepKinds,
		WorkflowsPerChannel: safecast.IntToInt32(p.Limits.WorkflowsPerChannel), RunsPerHour: safecast.IntToInt32(p.Limits.RunsPerHour),
		RunsAtOnce: safecast.IntToInt32(p.Limits.RunsAtOnce), FailuresBeforePause: safecast.IntToInt32(p.Limits.FailuresBeforePause),
		RunDepth: safecast.IntToInt32(p.Limits.RunDepth), StepsPerDefinition: safecast.IntToInt32(p.Limits.StepsPerDefinition),
		BranchesPerParallel: safecast.IntToInt32(p.Limits.BranchesPerParallel), MinIntervalMinutes: safecast.IntToInt32(p.Limits.MinIntervalMinutes),
		DataPerRun: safecast.IntToInt32(p.Limits.DataPerRun), RetentionDays: safecast.IntToInt32(p.RetentionDays),
		UpdatedBy: nullable(p.UpdatedBy), UpdatedAt: p.UpdatedAt,
		PersonWorkflows: p.PersonWorkflows, WorkflowsPerPerson: safecast.IntToInt32(p.WorkflowsPerPerson),
	}
	var n int64
	var err error
	if from == 0 {
		n, err = s.q(ctx).InsertPolicy(ctx, in)
	} else {
		n, err = s.q(ctx).UpdatePolicy(ctx, gen.UpdatePolicyParams{
			Version: in.Version, Creators: in.Creators, StepKinds: in.StepKinds, WorkflowsPerChannel: in.WorkflowsPerChannel,
			RunsPerHour: in.RunsPerHour, RunsAtOnce: in.RunsAtOnce, FailuresBeforePause: in.FailuresBeforePause, RunDepth: in.RunDepth,
			StepsPerDefinition: in.StepsPerDefinition, BranchesPerParallel: in.BranchesPerParallel, MinIntervalMinutes: in.MinIntervalMinutes,
			DataPerRun: in.DataPerRun, RetentionDays: in.RetentionDays, UpdatedBy: in.UpdatedBy, UpdatedAt: in.UpdatedAt, FromVersion: safecast.IntToInt32(from),
			PersonWorkflows: in.PersonWorkflows, WorkflowsPerPerson: in.WorkflowsPerPerson,
		})
	}
	if err == nil && n == 0 {
		return workflows.ErrStale
	}
	return err
}
