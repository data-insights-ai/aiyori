// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// Personal is the module's part of the personal data (ADR 0016): a
// person's scheduled messages and the proposals waiting for them in their export, deleted with their
// account. It is StageActing: a scheduled message posts as its author, so
// it stops before chat erases their messages.
func Personal(s *scheduledmessages.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.DeleteAllOf(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			all, err := s.AllOf(ctx, me)
			if err != nil {
				return nil, err
			}
			proposals, err := s.ProposalsFor(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("scheduledMessages", module.All(all, exportedScheduled))
				w.Items("messageProposals", module.All(proposals, exportedProposal))
			}, err
		},
	}
}

func exportedScheduled(m scheduledmessages.Scheduled) api.ExportedScheduledMessage {
	return api.ExportedScheduledMessage{
		ChannelId: types.UUID(m.ChannelID), ThreadRootId: optionalID(m.ThreadRootID), Text: m.Markdown,
		SendAt: m.SendAt, State: api.ScheduledMessageState(m.State), CreatedAt: m.CreatedAt,
	}
}
