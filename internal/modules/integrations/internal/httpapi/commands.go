// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// ListCommands implements api.StrictServerInterface.
func (h *Handlers) ListCommands(ctx context.Context, r api.ListCommandsRequestObject) (api.ListCommandsResponseObject, error) {
	list, err := h.commands.Commands(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	out := api.ListCommands200JSONResponse{Items: make([]api.Command, len(list))}
	for n, c := range list {
		out.Items[n] = api.Command{Name: c.Name, Description: c.Description, ArgumentHint: c.ArgumentHint, Source: api.CommandSource(c.Source)}
	}
	return out, nil
}

// RunCommand implements api.StrictServerInterface.
func (h *Handlers) RunCommand(ctx context.Context, r api.RunCommandRequestObject) (api.RunCommandResponseObject, error) {
	run := module.SlashRun{Name: r.Body.Name}
	if r.Body.Arguments != nil {
		run.Arguments = *r.Body.Arguments
	}
	if r.Body.ThreadRootId != nil {
		run.ThreadRootID = uuid.UUID(*r.Body.ThreadRootId)
	}
	result, err := h.commands.RunCommand(ctx, uuid.UUID(r.ChannelId), run)
	if err != nil {
		return nil, err
	}
	return api.RunCommand200JSONResponse(toCommandResult(result)), nil
}

func toCommandResult(result module.SlashResult) api.CommandResult {
	out := api.CommandResult{Visibility: api.CommandVisibility(result.Visibility)}
	if result.MessageID != (uuid.UUID{}) {
		out.MessageId = new(types.UUID(result.MessageID))
	}
	if result.Visibility == module.SlashPrivate {
		out.Markdown = new(result.Markdown)
	}
	if result.AssistantID != (uuid.UUID{}) {
		out.AgentId = new(types.UUID(result.AssistantID))
	}
	if result.AnswerID != (uuid.UUID{}) {
		out.AnswerId = new(types.UUID(result.AnswerID))
	}
	if result.WorkflowRunID != (uuid.UUID{}) {
		out.WorkflowRunId = new(types.UUID(result.WorkflowRunID))
	}
	if result.Problem != "" {
		out.Problem = new(api.CommandProblem(result.Problem))
	}
	return out
}

// ListSlashCommands implements api.StrictServerInterface.
