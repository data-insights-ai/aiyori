// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// Personal is the module's part of the personal data (ADR 0016): the
// workflows a person owns, the versions they wrote and the runs they
// started in their export; on erasure they stay with their channels,
// paused and without owner, and name the person no more. It is StageActing: a
// workflow acts in its owner's name, so it stops before chat erases them.
func Personal(s *workflows.Service, r *runs.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			data, err := s.PersonalData(ctx, me)
			if err != nil {
				return nil, err
			}
			started, err := r.StartedBy(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("workflows", module.All(data.Workflows, exportedWorkflow))
				w.Items("workflowVersions", module.All(data.Versions, exportedVersion))
				w.Items("workflowRuns", module.All(started, exportedRun))
			}, err
		},
	}
}

func exportedVersion(v workflows.WrittenVersion) api.ExportedWorkflowVersion {
	return api.ExportedWorkflowVersion{WorkflowId: types.UUID(v.WorkflowID), Version: v.Number, CreatedAt: v.CreatedAt}
}

func exportedWorkflow(w workflows.Workflow) api.ExportedWorkflow {
	return api.ExportedWorkflow{Id: types.UUID(w.ID), ChannelId: types.UUID(w.ChannelID), Name: w.Name, CreatedAt: w.CreatedAt}
}

func exportedRun(r workflows.Run) api.ExportedWorkflowRun {
	return api.ExportedWorkflowRun{Id: types.UUID(r.ID), WorkflowId: types.UUID(r.WorkflowID), CreatedAt: r.CreatedAt}
}
