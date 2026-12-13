// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// Personal is the module's part of the personal data (ADR 0016): a
// person's drafts with their full text in their export, deleted with
// their account, and by the retention sweep once not saved for maxAge.
// It is StageData: a draft only records what the person wrote, nothing
// of the module writes in their name.
func Personal(s *drafts.Service, maxAge time.Duration) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Retain: func(ctx context.Context, _ module.Retention) (module.Removed, error) {
			n, err := s.Expire(ctx, maxAge)
			return module.Removed{"drafts": n}, err
		},
		Erase: func(ctx context.Context, e module.Erasure) error { return s.DeleteAllOf(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			all, err := s.AllOf(ctx, me)
			return func(w module.ExportWriter) { w.Items("drafts", module.All(all, exportedDraft)) }, err
		},
	}
}

func exportedDraft(d drafts.Draft) api.ExportedDraft {
	return api.ExportedDraft{ChannelId: types.UUID(d.ChannelID), ThreadRootId: optionalID(d.ThreadRootID), Text: d.Markdown, UpdatedAt: d.UpdatedAt}
}
