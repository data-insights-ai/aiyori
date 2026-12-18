// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/paging"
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
		out.AssistantId = new(types.UUID(result.AssistantID))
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
func (h *Handlers) ListSlashCommands(ctx context.Context, _ api.ListSlashCommandsRequestObject) (api.ListSlashCommandsResponseObject, error) {
	list, err := h.commands.RegisteredCommands(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListSlashCommands200JSONResponse{Items: make([]api.SlashCommand, len(list))}
	for n, i := range list {
		out.Items[n] = toCommand(i)
	}
	return out, nil
}

// CreateSlashCommand implements api.StrictServerInterface.
func (h *Handlers) CreateSlashCommand(ctx context.Context, r api.CreateSlashCommandRequestObject) (api.CreateSlashCommandResponseObject, error) {
	in := integrations.NewCommand{Name: r.Body.Name, Description: r.Body.Description, URL: r.Body.Url,
		Visibility: module.SlashVisibility(r.Body.Visibility), BearerToken: r.Body.BearerToken}
	if r.Body.ArgumentHint != nil {
		in.ArgumentHint = *r.Body.ArgumentHint
	}
	issued, err := h.commands.CreateCommand(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateSlashCommand201JSONResponse{Command: toCommand(issued.Integration), Secret: issued.Secret}, nil
}

// UpdateSlashCommand implements api.StrictServerInterface.
func (h *Handlers) UpdateSlashCommand(ctx context.Context, r api.UpdateSlashCommandRequestObject) (api.UpdateSlashCommandResponseObject, error) {
	change := integrations.CommandChange{Description: r.Body.Description, ArgumentHint: r.Body.ArgumentHint, URL: r.Body.Url, BearerToken: r.Body.BearerToken}
	if r.Body.Visibility != nil {
		change.Visibility = new(module.SlashVisibility(*r.Body.Visibility))
	}
	i, err := h.commands.UpdateCommand(ctx, uuid.UUID(r.CommandId), change)
	if err != nil {
		return nil, err
	}
	return api.UpdateSlashCommand200JSONResponse(toCommand(i)), nil
}

// DeleteSlashCommand implements api.StrictServerInterface.
func (h *Handlers) DeleteSlashCommand(ctx context.Context, r api.DeleteSlashCommandRequestObject) (api.DeleteSlashCommandResponseObject, error) {
	if err := h.commands.DeleteCommand(ctx, uuid.UUID(r.CommandId)); err != nil {
		return nil, err
	}
	return api.DeleteSlashCommand204Response{}, nil
}

// RotateSlashCommandSecret implements api.StrictServerInterface.
func (h *Handlers) RotateSlashCommandSecret(
	ctx context.Context, r api.RotateSlashCommandSecretRequestObject,
) (api.RotateSlashCommandSecretResponseObject, error) {
	issued, err := h.commands.RotateCommandSecret(ctx, uuid.UUID(r.CommandId))
	if err != nil {
		return nil, err
	}
	return api.RotateSlashCommandSecret200JSONResponse{Command: toCommand(issued.Integration), Secret: issued.Secret}, nil
}

// ListSlashCommandDeliveries implements api.StrictServerInterface.
func (h *Handlers) ListSlashCommandDeliveries(
	ctx context.Context, r api.ListSlashCommandDeliveriesRequestObject,
) (api.ListSlashCommandDeliveriesResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, integrations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.commands.CommandDeliveries(ctx, uuid.UUID(r.CommandId), before, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListSlashCommandDeliveries200JSONResponse(toDeliveries(page)), nil
}
