// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// ProposeMessage implements api.ScheduledmessagesOperations.
func (h *Handlers) ProposeMessage(ctx context.Context, r api.ProposeMessageRequestObject) (api.ProposeMessageResponseObject, error) {
	m, err := h.service.Propose(ctx, scheduledmessages.NewProposal{
		ChannelID: uuid.UUID(r.Body.ChannelId), ThreadRootID: uuid.UUID(maybe.Value(r.Body.ThreadRootId)), Markdown: r.Body.Markdown,
	})
	if err != nil {
		return nil, err
	}
	return api.ProposeMessage201JSONResponse(toProposal(m)), nil
}

// GetMessageProposal implements api.ScheduledmessagesOperations.
func (h *Handlers) GetMessageProposal(ctx context.Context, r api.GetMessageProposalRequestObject) (api.GetMessageProposalResponseObject, error) {
	m, err := h.service.MessageProposal(ctx, uuid.UUID(r.MessageProposalId))
	if err != nil {
		return nil, err
	}
	return api.GetMessageProposal200JSONResponse(toProposal(m)), nil
}

// DiscardMessageProposal implements api.ScheduledmessagesOperations.
func (h *Handlers) DiscardMessageProposal(ctx context.Context, r api.DiscardMessageProposalRequestObject) (api.DiscardMessageProposalResponseObject, error) {
	if err := h.service.DiscardProposal(ctx, uuid.UUID(r.MessageProposalId)); err != nil {
		return nil, err
	}
	return api.DiscardMessageProposal204Response{}, nil
}

func toProposal(m scheduledmessages.Proposal) api.MessageProposal {
	return api.MessageProposal{
		Id: types.UUID(m.ID), AccountId: types.UUID(m.UserID), OwnerId: types.UUID(m.OwnerID), ChannelId: types.UUID(m.ChannelID),
		ThreadRootId: optionalID(m.ThreadRootID), Markdown: m.Markdown, CreatedAt: m.CreatedAt,
	}
}

func exportedProposal(m scheduledmessages.Proposal) api.ExportedMessageProposal {
	return api.ExportedMessageProposal{
		AccountId: types.UUID(m.UserID), ChannelId: types.UUID(m.ChannelID), ThreadRootId: optionalID(m.ThreadRootID),
		Text: m.Markdown, CreatedAt: m.CreatedAt,
	}
}
