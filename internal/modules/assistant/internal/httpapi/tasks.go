// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListAgentTasks implements api.StrictServerInterface.
func (h *Handlers) ListAgentTasks(ctx context.Context, r api.ListAgentTasksRequestObject) (api.ListAgentTasksResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, tasks.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	var assistantID uuid.UUID
	if r.Params.AgentId != nil {
		assistantID = uuid.UUID(*r.Params.AgentId)
	}
	p, err := h.tasks.AssistantTasks(ctx, assistantID, after, maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantTask, len(p.Items))
	for i, t := range p.Items {
		items[i] = toAssistantTask(t)
	}
	var next *string
	if p.Next != (uuid.UUID{}) {
		next = new(p.Next.String())
	}
	return api.ListAgentTasks200JSONResponse{Items: items, NextCursor: next}, nil
}

// CancelAgentTask implements api.StrictServerInterface.
func (h *Handlers) CancelAgentTask(ctx context.Context, r api.CancelAgentTaskRequestObject) (api.CancelAgentTaskResponseObject, error) {
	if err := h.tasks.CancelAgentTask(ctx, uuid.UUID(r.AgentTaskId)); err != nil {
		return nil, err
	}
	return api.CancelAgentTask204Response{}, nil
}

// CreateAgentTask implements api.StrictServerInterface.
func (h *Handlers) CreateAgentTask(ctx context.Context, r api.CreateAgentTaskRequestObject) (api.CreateAgentTaskResponseObject, error) {
	b := r.Body
	in := tasks.NewRecurring{Instruction: b.Instruction, First: b.FirstRunAt, Repeat: tasks.Repeat(b.Repeat), TimeZone: b.TimeZone}
	if b.ChannelId != nil {
		in.ChannelID = uuid.UUID(*b.ChannelId)
	}
	t, err := h.tasks.SetRecurring(ctx, uuid.UUID(b.AgentId), in)
	if err != nil {
		return nil, err
	}
	return api.CreateAgentTask201JSONResponse(toAssistantTask(t)), nil
}

func toAssistantTask(t tasks.AssistantTask) api.AssistantTask {
	out := api.AssistantTask{
		Id: types.UUID(t.ID), Kind: api.AssistantTaskKind(t.Kind), AgentId: types.UUID(t.AssistantID), UserId: types.UUID(t.UserID),
		ChannelId: taskID(t.ChannelID), ThreadRootId: taskID(t.ThreadRootID), Instruction: optional(t.Instruction),
		RunAt: taskTime(t.RunAt), TimeZone: optional(t.TimeZone), Tool: optional(t.Tool), Status: optional(t.Status),
		Canceled: t.Canceled, Withheld: t.Withheld, CreatedAt: t.CreatedAt,
	}
	if t.Repeat != "" {
		out.Repeat = new(api.AssistantTaskRepeat(t.Repeat))
	}
	return out
}

func taskID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func taskTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
