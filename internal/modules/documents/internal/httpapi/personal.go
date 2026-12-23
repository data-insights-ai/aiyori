// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Personal is the module's part of a person's data: the documents they
// created and the commits they sent. Erasing drops their name and keeps the
// text, as for a channel's messages; nothing of the module writes as them
// (StageData).
func Personal(s *documents.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			kept, err := s.AllOf(ctx, me)
			if err != nil {
				return nil, err
			}
			changes, err := toCommits(kept.Commits)
			return func(w module.ExportWriter) {
				w.Items("documents", module.All(kept.Documents, toDocument))
				w.Items("documentChanges", module.All(changes, func(c api.DocumentCommit) api.DocumentCommit { return c }))
			}, err
		},
	}
}
