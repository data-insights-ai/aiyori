// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// Personal is the module's part of a person's data: their name on the
// other side of every shared channel, which a deletion clears there (a
// signed author.removed). The shares are the workspace's and the copies
// the channel's, so the export has none of it. It tells the other side in
// the person's stead, before the core's chat (StageActing).
func Personal(s *shares.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.AuthorRemoved(ctx, e.Person) },
		Export: func(context.Context, uuid.UUID) (func(module.ExportWriter), error) {
			return func(module.ExportWriter) {}, nil
		},
	}
}
