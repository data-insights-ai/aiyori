// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListWorkflowRuns implements api.WorkflowsOperations. The cursor is the
// id of the last run of the page before.
func (h *Handlers) ListWorkflowRuns(ctx context.Context, r api.ListWorkflowRunsRequestObject) (api.ListWorkflowRunsResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, workflows.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	limit = paging.Limit(limit)
	list, next, err := h.runs.ListIn(ctx, uuid.UUID(r.WorkflowId), idOf(r.Params.ChannelId), before, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListWorkflowRuns200JSONResponse{Items: make([]api.WorkflowRun, len(list))}
	for i, d := range list {
		out.Items[i] = toRun(d)
	}
	if next != (uuid.UUID{}) {
		out.NextCursor = new(next.String())
	}
	return out, nil
}

// StartWorkflowRun implements api.WorkflowsOperations.
func (h *Handlers) StartWorkflowRun(ctx context.Context, r api.StartWorkflowRunRequestObject) (api.StartWorkflowRunResponseObject, error) {
	text, channelID := "", uuid.UUID{}
	if r.Body != nil {
		text, channelID = deref(r.Body.Text), idOf(r.Body.ChannelId)
	}
	d, err := h.runs.StartIn(ctx, uuid.UUID(r.WorkflowId), channelID, text)
	if err != nil {
		return nil, err
	}
	return api.StartWorkflowRun201JSONResponse(toRun(d)), nil
}

// GetWorkflowRun implements api.WorkflowsOperations.
func (h *Handlers) GetWorkflowRun(ctx context.Context, r api.GetWorkflowRunRequestObject) (api.GetWorkflowRunResponseObject, error) {
	d, err := h.runs.Get(ctx, uuid.UUID(r.WorkflowRunId))
	if err != nil {
		return nil, err
	}
	return api.GetWorkflowRun200JSONResponse(toRun(d)), nil
}

// CancelWorkflowRun implements api.WorkflowsOperations.
func (h *Handlers) CancelWorkflowRun(ctx context.Context, r api.CancelWorkflowRunRequestObject) (api.CancelWorkflowRunResponseObject, error) {
	d, err := h.runs.Cancel(ctx, uuid.UUID(r.WorkflowRunId))
	if err != nil {
		return nil, err
	}
	return api.CancelWorkflowRun200JSONResponse(toRun(d)), nil
}

// RetryWorkflowRun implements api.WorkflowsOperations.
func (h *Handlers) RetryWorkflowRun(ctx context.Context, r api.RetryWorkflowRunRequestObject) (api.RetryWorkflowRunResponseObject, error) {
	d, err := h.runs.Retry(ctx, uuid.UUID(r.WorkflowRunId))
	if err != nil {
		return nil, err
	}
	return api.RetryWorkflowRun200JSONResponse(toRun(d)), nil
}

func toRun(d runs.Detail) api.WorkflowRun {
	out := api.WorkflowRun{
		Id: types.UUID(d.ID), WorkflowId: types.UUID(d.WorkflowID), Version: d.Version, ChannelId: optionalID(d.ChannelID),
		State: api.WorkflowRunState(d.State), Trigger: d.Trigger, StartedBy: optionalID(d.StartedBy), Error: optionalText(d.Error),
		WaitUntil: optionalTime(d.WaitUntil), Steps: make([]api.WorkflowRunStep, len(d.Steps)),
		CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, EndedAt: optionalTime(d.EndedAt),
	}
	if d.Data != nil {
		out.Data = new(d.Data)
	}
	if d.CostUSD != nil {
		out.CostUsd = new(*d.CostUSD)
	}
	for i, st := range d.Steps {
		out.Steps[i] = api.WorkflowRunStep{
			Path: st.Path, StepId: st.StepID, Kind: st.Kind, State: api.WorkflowRunStepState(st.State), Error: optionalText(st.Error),
			MessageId: optionalID(st.MessageID()), StartedAt: st.StartedAt, EndedAt: optionalTime(st.EndedAt),
		}
		if c, asks := d.Asked[st.Path]; asks {
			out.Steps[i].Call = &api.WorkflowRunCall{
				Tool: c.Tool, Input: c.Input, Recipients: append([]string{}, c.Recipients...), MessageId: types.UUID(c.MessageID),
			}
		}
	}
	return out
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return new(s)
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t)
}
