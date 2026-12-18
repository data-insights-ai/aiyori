// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"slices"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// Personal is the module's part of a person's data (ADR 0016): the
// applied templates they own are theirs, exported and deleted with the
// account; the others they applied lose who applied them.
func Personal(s *applying.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			owned, err := s.OwnedBy(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("appliedTemplates", module.All(owned, exported))
			}, err
		},
	}
}

func exported(a applying.Applied) api.ExportedAppliedAssistantTemplate {
	return api.ExportedAppliedAssistantTemplate{
		Id: types.UUID(a.ID), TemplateId: a.TemplateID, TemplateVersion: a.Version, Values: a.Values, AppliedAt: a.AppliedAt,
		Parts: toParts(slices.Clone(a.Parts)),
	}
}
