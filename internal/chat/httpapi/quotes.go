// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
)

// QuoteMessage implements api.StrictServerInterface.
func (h *Handlers) QuoteMessage(ctx context.Context, r api.QuoteMessageRequestObject) (api.QuoteMessageResponseObject, error) {
	in := messages.QuoteRequest{
		ChannelID: uuid.UUID(r.Body.ChannelId), AlsoInChannel: r.Body.AlsoInChannel != nil && *r.Body.AlsoInChannel,
		AttachmentIDs: attachmentIDs(r.Body.AttachmentIds), Once: api.PostingOf(ctx),
	}
	if r.Body.Markdown != nil {
		in.Markdown = *r.Body.Markdown
	}
	if r.Body.ThreadRootId != nil {
		in.ThreadRootID = uuid.UUID(*r.Body.ThreadRootId)
	}
	m, err := h.parts.Messages.Quote(ctx, uuid.UUID(r.MessageId), in)
	if err != nil {
		return nil, err
	}
	return api.QuoteMessage201JSONResponse(ToMessage(ctx, m)), nil
}

// MarkMessageUnread implements api.StrictServerInterface.
func (h *Handlers) MarkMessageUnread(ctx context.Context, r api.MarkMessageUnreadRequestObject) (api.MarkMessageUnreadResponseObject, error) {
	if err := h.parts.Reading.MarkUnread(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.MarkMessageUnread204Response{}, nil
}

// toQuote is the message a quote names; nil for every other message.
func toQuote(q chat.Quote) *api.MessageQuote {
	if q.AuthorID == (uuid.UUID{}) {
		return nil
	}
	out := &api.MessageQuote{AuthorId: types.UUID(q.AuthorID), CreatedAt: q.CreatedAt}
	if q.MessageID != (uuid.UUID{}) {
		out.MessageId = new(types.UUID(q.MessageID))
	}
	return out
}
