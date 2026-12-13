// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
)

// Personal is the module's part of a person's data: the custom emoji they
// added, in the export as customEmoji. They are the workspace's and stay
// when the account is deleted; a demo visitor's go with the visit. It
// erases after the core (StageData): an emoji acts in nobody's name.
func Personal(s *emoji.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error {
			if !e.Visitor {
				return nil
			}
			return s.EraseVisitor(ctx, e.Person)
		},
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			added, err := s.AddedBy(ctx, me)
			return func(w module.ExportWriter) { w.Items("customEmoji", module.All(added, exported)) }, err
		},
	}
}

func exported(e emoji.CustomEmoji) api.ExportedEmoji {
	return api.ExportedEmoji{Name: e.Name, ContentType: e.ContentType, CreatedAt: e.CreatedAt}
}
