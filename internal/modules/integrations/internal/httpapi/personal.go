// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Personal is the module's part of a person's data: the webhooks they
// created, which a deletion removes as deleting each does. A channel's
// webhook is the channel's, so the export has none of them; a service
// account's is the URL the person gave it, so the export has it, without
// its secret. Slash commands and allowed hosts are the workspace's and
// stay. It disables the channel webhooks' accounts in the person's stead,
// before the core's chat (StageActing).
func Personal(s *integrations.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.RemoveWebhooksOf(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			hooks, err := s.AccountWebhooksCreatedBy(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("serviceAccountWebhooks", module.All(hooks, func(i integrations.Integration) api.ExportedAccountWebhook {
					return api.ExportedAccountWebhook{AccountId: types.UUID(i.AccountID), Url: i.URL, CreatedAt: i.CreatedAt}
				}))
			}, err
		},
	}
}
