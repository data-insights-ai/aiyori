// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// ListAssistantEventRules implements api.StrictServerInterface.
func (h *Handlers) ListAssistantEventRules(ctx context.Context, r api.ListAssistantEventRulesRequestObject) (api.ListAssistantEventRulesResponseObject, error) {
	list, err := h.events.Rules(ctx, uuid.UUID(r.Params.ChannelId))
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantEventRule, len(list))
	for i, rule := range list {
		items[i] = toEventRule(rule)
	}
	return api.ListAssistantEventRules200JSONResponse{Items: items}, nil
}

// CreateAssistantEventRule implements api.StrictServerInterface.
func (h *Handlers) CreateAssistantEventRule(
	ctx context.Context, r api.CreateAssistantEventRuleRequestObject,
) (api.CreateAssistantEventRuleResponseObject, error) {
	b := r.Body
	in := rules.Rule{
		ChannelID: uuid.UUID(b.ChannelId), AssistantID: uuid.UUID(b.AssistantId), Name: b.Name, Kind: rules.Kind(b.Kind),
		Words: maybe.Value(b.Words), Pattern: maybe.Value(b.Pattern), Instruction: maybe.Value(b.Instruction), AfterMinutes: maybe.Value(b.AfterMinutes),
		Paused: maybe.Value(b.Paused),
	}
	if b.SenderId != nil {
		in.SenderID = uuid.UUID(*b.SenderId)
	}
	created, err := h.events.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateAssistantEventRule201JSONResponse(toEventRule(created)), nil
}

// UpdateAssistantEventRule implements api.StrictServerInterface.
func (h *Handlers) UpdateAssistantEventRule(
	ctx context.Context, r api.UpdateAssistantEventRuleRequestObject,
) (api.UpdateAssistantEventRuleResponseObject, error) {
	b := r.Body
	c := rules.Change{
		Version: b.Version, Name: b.Name, Words: b.Words, Pattern: b.Pattern, Instruction: b.Instruction,
		AfterMinutes: b.AfterMinutes, Paused: b.Paused,
	}
	updated, err := h.events.Update(ctx, uuid.UUID(r.EventRuleId), c)
	if err != nil {
		return nil, err
	}
	return api.UpdateAssistantEventRule200JSONResponse(toEventRule(updated)), nil
}

// DeleteAssistantEventRule implements api.StrictServerInterface.
func (h *Handlers) DeleteAssistantEventRule(
	ctx context.Context, r api.DeleteAssistantEventRuleRequestObject,
) (api.DeleteAssistantEventRuleResponseObject, error) {
	if err := h.events.Delete(ctx, uuid.UUID(r.EventRuleId)); err != nil {
		return nil, err
	}
	return api.DeleteAssistantEventRule204Response{}, nil
}

func toEventRule(r rules.Rule) api.AssistantEventRule {
	out := api.AssistantEventRule{
		Id: types.UUID(r.ID), ChannelId: types.UUID(r.ChannelID), AssistantId: types.UUID(r.AssistantID), Name: r.Name,
		Kind: api.AssistantEventRuleKind(r.Kind), Words: orEmpty(r.Words), Paused: r.Paused, Manageable: r.Manageable,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.Pattern != "" {
		out.Pattern = new(r.Pattern)
	}
	if r.SenderID != (uuid.UUID{}) {
		out.SenderId = new(types.UUID(r.SenderID))
	}
	if r.Instruction != "" {
		out.Instruction = new(r.Instruction)
	}
	if r.AfterMinutes != 0 {
		out.AfterMinutes = new(r.AfterMinutes)
	}
	if r.CreatedBy != (uuid.UUID{}) {
		out.CreatedBy = new(types.UUID(r.CreatedBy))
	}
	return out
}
