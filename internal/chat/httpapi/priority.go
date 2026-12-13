// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// AcknowledgeMessage implements api.StrictServerInterface.
func (h *Handlers) AcknowledgeMessage(ctx context.Context, r api.AcknowledgeMessageRequestObject) (api.AcknowledgeMessageResponseObject, error) {
	if err := h.parts.Acks.Acknowledge(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.AcknowledgeMessage204Response{}, nil
}

// UnacknowledgeMessage implements api.StrictServerInterface.
func (h *Handlers) UnacknowledgeMessage(ctx context.Context, r api.UnacknowledgeMessageRequestObject) (api.UnacknowledgeMessageResponseObject, error) {
	if err := h.parts.Acks.Unacknowledge(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.UnacknowledgeMessage204Response{}, nil
}

// toPriority is a message's priority, nil for a standard one that asks
// for no acknowledgement, and who acknowledged one that asks, nil for
// one that does not or is deleted.
func toPriority(m chat.MessageView) (*api.MessagePriority, *[]api.Acknowledgement) {
	p := module.PriorityToAPI(m.Priority)
	if !m.Priority.RequestAck || m.Deleted() {
		return p, nil
	}
	acks := make([]api.Acknowledgement, len(m.Acknowledgements))
	for i, a := range m.Acknowledgements {
		acks[i] = api.Acknowledgement{UserId: types.UUID(a.UserID), AcknowledgedAt: a.At}
	}
	return p, &acks
}
