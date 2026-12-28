// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListMessages implements api.StrictServerInterface.
func (h *Handlers) ListMessages(ctx context.Context, r api.ListMessagesRequestObject) (api.ListMessagesResponseObject, error) {
	list, err := listOf(ctx, uuid.UUID(r.ChannelId), seekOf(r.Params.Cursor, r.Params.After, r.Params.Around, r.Params.Limit),
		pager{h.parts.History.Messages, h.parts.History.MessagesAfter, h.parts.History.MessagesAround})
	return api.ListMessages200JSONResponse(list), err
}

// seek is how a list (a channel's, a thread's) is asked for a page.
type seek struct {
	cursor, after *string
	around        *types.UUID
	limit         *int
}

func seekOf(cursor, after *string, around *types.UUID, limit *int) seek {
	return seek{cursor: cursor, after: after, around: around, limit: limit}
}

// pager reads a list (its id first) from a cursor older, after one newer,
// or around one; the service's methods for a channel or a thread.
type pager struct {
	before, after, around func(ctx context.Context, list, cursor uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
}

// listOf is the page pageOf reads, as the API lists it.
func listOf(ctx context.Context, id uuid.UUID, p seek, list pager) (api.MessageList, error) {
	page, err := pageOf(ctx, id, p, list)
	return api.MessageList{Items: toMessages(ctx, page.Items), NextCursor: nextCursor(page.Next), PrevCursor: nextCursor(page.Prev)}, err
}

// pageOf reads the page of the list id that the one of cursor, after and
// around asks for.
func pageOf(ctx context.Context, id uuid.UUID, p seek, list pager) (chat.Page[chat.MessageView], error) {
	n := limit(p.limit)
	given := 0
	for _, set := range []bool{p.cursor != nil, p.after != nil, p.around != nil} {
		if set {
			given++
		}
	}
	if given > 1 {
		return chat.Page[chat.MessageView]{}, fmt.Errorf("%w: give one of cursor, after and around", chat.ErrInvalidInput)
	}
	switch {
	case p.around != nil:
		return list.around(ctx, id, uuid.UUID(*p.around), n)
	case p.after != nil:
		// The nil id, before every message, starts at the oldest.
		after, err := paging.Cursor(p.after, chat.ErrInvalidInput)
		if err != nil || *p.after == "" {
			return chat.Page[chat.MessageView]{}, fmt.Errorf("%w: after: not one this API gave", chat.ErrInvalidInput)
		}
		return list.after(ctx, id, after, n)
	}
	before, err := paging.Cursor(p.cursor, chat.ErrInvalidInput)
	if err != nil {
		return chat.Page[chat.MessageView]{}, err
	}
	return list.before(ctx, id, before, n)
}

// PostMessage implements api.StrictServerInterface.
func (h *Handlers) PostMessage(ctx context.Context, r api.PostMessageRequestObject) (api.PostMessageResponseObject, error) {
	in := chat.NewMessage{
		Markdown: r.Body.Markdown, AlsoInChannel: r.Body.AlsoInChannel != nil && *r.Body.AlsoInChannel,
		AttachmentIDs: attachmentIDs(r.Body.AttachmentIds), Once: api.PostingOf(ctx),
	}
	if r.Body.ThreadRootId != nil {
		in.ThreadRootID = uuid.UUID(*r.Body.ThreadRootId)
	}
	if r.Body.AgentHops != nil {
		in.AgentDepth = *r.Body.AgentHops
	}
	interaction, err := toNewInteraction(r.Body.Interaction)
	if err != nil {
		return nil, err
	}
	in.Priority = module.PriorityFromAPI(r.Body.Priority)
	if in.Sealed, err = sealed(r.Body.Ciphertext, r.Body.Epoch); err != nil {
		return nil, err
	}
	if in.ID, in.ReplyID, err = postedID(in.Sealed, r.Body.Id); err != nil {
		return nil, err
	}
	in.Interaction, in.Poll, in.SealedPoll = interaction, toNewPoll(r.Body.Poll), toNewSealedPoll(r.Body.SealedPoll)
	m, err := h.parts.Messages.Post(ctx, uuid.UUID(r.ChannelId), in)
	if err != nil {
		return nil, err
	}
	return api.PostMessage201JSONResponse(ToMessage(ctx, m)), nil
}

// EditMessage implements api.StrictServerInterface.
func (h *Handlers) EditMessage(ctx context.Context, r api.EditMessageRequestObject) (api.EditMessageResponseObject, error) {
	s, err := sealed(r.Body.Ciphertext, r.Body.Epoch)
	if err != nil {
		return nil, err
	}
	var m chat.MessageView
	if s != nil {
		if r.Body.Markdown != nil {
			return nil, fmt.Errorf("%w: markdown or ciphertext, not both", chat.ErrInvalidInput)
		}
		m, err = h.parts.Messages.EditSealed(ctx, uuid.UUID(r.MessageId), s, attachmentIDs(r.Body.AttachmentIds)...)
	} else {
		m, err = h.parts.Messages.Edit(ctx, uuid.UUID(r.MessageId), r.Body.Markdown, attachmentIDs(r.Body.AttachmentIds)...)
	}
	if err != nil {
		return nil, err
	}
	return api.EditMessage200JSONResponse(ToMessage(ctx, m)), nil
}

// DeleteMessage implements api.StrictServerInterface.
func (h *Handlers) DeleteMessage(ctx context.Context, r api.DeleteMessageRequestObject) (api.DeleteMessageResponseObject, error) {
	if err := h.parts.Messages.Delete(ctx, uuid.UUID(r.MessageId)); err != nil {
		return nil, err
	}
	return api.DeleteMessage204Response{}, nil
}

// ListMessageVersions implements api.StrictServerInterface.
func (h *Handlers) ListMessageVersions(ctx context.Context, r api.ListMessageVersionsRequestObject) (api.ListMessageVersionsResponseObject, error) {
	versions, err := h.parts.History.History(ctx, uuid.UUID(r.MessageId))
	if err != nil {
		return nil, err
	}
	items := make([]api.MessageVersion, len(versions))
	for i, v := range versions {
		items[i] = api.MessageVersion{Version: v.Number, Markdown: v.Markdown, CreatedAt: v.CreatedAt}
	}
	return api.ListMessageVersions200JSONResponse{Items: items}, nil
}

// GetMessage implements api.StrictServerInterface.
func (h *Handlers) GetMessage(ctx context.Context, r api.GetMessageRequestObject) (api.GetMessageResponseObject, error) {
	m, err := h.service.Message(ctx, uuid.UUID(r.MessageId))
	if err != nil {
		return nil, err
	}
	return api.GetMessage200JSONResponse(ToMessage(ctx, m)), nil
}

// GetMessages implements api.StrictServerInterface.
func (h *Handlers) GetMessages(ctx context.Context, r api.GetMessagesRequestObject) (api.GetMessagesResponseObject, error) {
	ids := make([]uuid.UUID, len(r.Params.MessageIds))
	for i, id := range r.Params.MessageIds {
		ids[i] = uuid.UUID(id)
	}
	views, unavailable, err := h.service.MessagesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	gone := make([]types.UUID, len(unavailable))
	for i, id := range unavailable {
		gone[i] = types.UUID(id)
	}
	return api.GetMessages200JSONResponse{Items: toMessages(ctx, views), Unavailable: gone}, nil
}

// ListReplies implements api.StrictServerInterface.
func (h *Handlers) ListReplies(ctx context.Context, r api.ListRepliesRequestObject) (api.ListRepliesResponseObject, error) {
	list, err := listOf(ctx, uuid.UUID(r.MessageId), seekOf(r.Params.Cursor, r.Params.After, r.Params.Around, r.Params.Limit),
		pager{h.parts.History.Replies, h.parts.History.RepliesAfter, h.parts.History.RepliesAround})
	return api.ListReplies200JSONResponse(list), err
}

// MarkChannelRead implements api.StrictServerInterface.
func (h *Handlers) MarkChannelRead(ctx context.Context, r api.MarkChannelReadRequestObject) (api.MarkChannelReadResponseObject, error) {
	if err := h.parts.Reading.MarkRead(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.MessageId)); err != nil {
		return nil, err
	}
	return api.MarkChannelRead204Response{}, nil
}

func toMessages(ctx context.Context, in []chat.MessageView) []api.Message {
	out := make([]api.Message, len(in))
	for i, m := range in {
		out[i] = ToMessage(ctx, m)
	}
	return out
}

// AskAgent implements api.StrictServerInterface.
func (h *Handlers) AskAgent(ctx context.Context, r api.AskAgentRequestObject) (api.AskAgentResponseObject, error) {
	m, err := h.parts.Answers.Ask(ctx, uuid.UUID(r.MessageId), uuid.UUID(r.Body.AgentId))
	if err != nil {
		return nil, err
	}
	return api.AskAgent201JSONResponse(ToMessage(ctx, m)), nil
}

// toNotAsked is the assistants a posted message did not ask, for its author.
func toNotAsked(in []chat.NotAsked) []api.NotAskedAgent {
	out := make([]api.NotAskedAgent, len(in))
	for i, n := range in {
		out[i] = api.NotAskedAgent{AgentId: types.UUID(n.AssistantID), Reason: api.NotAskedAgentReason(n.Reason), Addable: n.Addable}
	}
	return out
}

// sealed is a message's ciphertext and epoch, which come together; nil
// without them.
func sealed(ciphertext *string, epoch *int64) (*chat.Sealed, error) {
	switch {
	case ciphertext == nil && epoch == nil:
		return nil, nil
	case ciphertext == nil || epoch == nil:
		return nil, fmt.Errorf("%w: ciphertext and epoch: both or neither", chat.ErrInvalidInput)
	}
	return &chat.Sealed{Ciphertext: *ciphertext, Epoch: *epoch}, nil
}

// postedID is what a message's id says: a sealed message's own, which the
// browser chose and sealed into the ciphertext (docs/adr/0006), a UUIDv7;
// a plain message's is the reply id of the call an agent answers, which
// chat checks.
func postedID(s *chat.Sealed, id *types.UUID) (own, reply uuid.UUID, err error) {
	switch {
	case s == nil && id == nil:
		return uuid.UUID{}, uuid.UUID{}, nil
	case s == nil:
		return uuid.UUID{}, uuid.UUID(*id), nil
	case id == nil || id[6]>>4 != 7:
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("%w: id: a UUIDv7 with ciphertext", chat.ErrInvalidInput)
	}
	return uuid.UUID(*id), uuid.UUID{}, nil
}
