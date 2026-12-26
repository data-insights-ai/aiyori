// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"slices"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// Personal is the module's part of a person's data (ADR 0016): the
// applied templates they own and the templates they wrote for themselves
// are theirs, exported and deleted with the account; the others they
// applied or wrote stay and lose them.
func Personal(s *applying.Service, t *templates.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			owned, err := s.OwnedBy(ctx, me)
			if err != nil {
				return nil, err
			}
			mine, err := t.WrittenBy(ctx, me)
			if err != nil {
				return nil, err
			}
			out := make([]api.ExportedAgentTemplate, len(mine))
			for i, w := range mine {
				if out[i], err = exportedWritten(w); err != nil {
					return nil, err
				}
			}
			return func(w module.ExportWriter) {
				w.Items("agentTemplates", module.All(out, func(w api.ExportedAgentTemplate) api.ExportedAgentTemplate { return w }))
				w.Items("appliedTemplates", module.All(owned, exported))
			}, nil
		},
	}
}

func exported(a applying.Applied) api.ExportedAppliedAgentTemplate {
	return api.ExportedAppliedAgentTemplate{
		Id: types.UUID(a.ID), TemplateId: a.TemplateID, TemplateVersion: a.Version, Values: a.Values, AppliedAt: a.AppliedAt,
		Parts: toParts(slices.Clone(a.Parts)),
	}
}

func exportedWritten(w templates.Written) (api.ExportedAgentTemplate, error) {
	def, err := toDefinition(w.ID.String(), w.Definition)
	return api.ExportedAgentTemplate{
		Id: types.UUID(w.ID), Scope: api.AgentTemplateScope(w.Scope), Version: w.Version, Definition: def, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}, err
}
