// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Personal is the module's part of the personal data (ADR 0016): the
// workflows a person owns and the versions they wrote in their export; on erasure they stay with
// their channels, paused and without owner. It is StageActing: a
// workflow acts in its owner's name, so it stops before chat erases them.
func Personal(s *workflows.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			data, err := s.PersonalData(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("workflows", module.All(data.Workflows, exportedWorkflow))
				w.Items("workflowVersions", module.All(data.Versions, exportedVersion))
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
