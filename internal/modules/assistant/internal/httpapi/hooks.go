// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// ListAssistantHooks implements api.StrictServerInterface.
func (h *Handlers) ListAssistantHooks(ctx context.Context, r api.ListAssistantHooksRequestObject) (api.ListAssistantHooksResponseObject, error) {
	f := hooks.Filter{Scope: hooks.Scope(r.Params.Scope.Stored())}
	if r.Params.OwnerId != nil {
		f.OwnerID = uuid.UUID(*r.Params.OwnerId)
	}
	list, err := h.hooks.Hooks(ctx, f)
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantHook, len(list))
	for i, k := range list {
		items[i] = toHook(k)
	}
	return api.ListAssistantHooks200JSONResponse{Items: items}, nil
}

// ListAssistantHookOwners implements api.StrictServerInterface.
func (h *Handlers) ListAssistantHookOwners(ctx context.Context, r api.ListAssistantHookOwnersRequestObject) (api.ListAssistantHookOwnersResponseObject, error) {
	list, err := h.hooks.Owners(ctx, hooks.Scope(r.Params.Scope.Stored()))
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantHookOwner, len(list))
	for i, o := range list {
		items[i] = api.AssistantHookOwner{OwnerId: types.UUID(o.ID), Hooks: o.Hooks}
	}
	return api.ListAssistantHookOwners200JSONResponse{Items: items}, nil
}

// CreateAssistantHook implements api.StrictServerInterface.
func (h *Handlers) CreateAssistantHook(ctx context.Context, r api.CreateAssistantHookRequestObject) (api.CreateAssistantHookResponseObject, error) {
	b := r.Body
	in := hooks.Hook{
		Scope: hooks.Scope(b.Scope.Stored()), Name: b.Name, Action: hooks.Action(b.Action), Tools: maybe.Value(b.Tools), Targets: maybe.Value(b.Targets),
		Pattern: maybe.Value(b.Pattern), MaxChars: maybe.Value(b.MaxChars), Priority: maybe.Value(b.Priority), Mode: hooks.Mode(maybe.Value(b.Mode)),
	}
	if b.OwnerId != nil {
		in.OwnerID = uuid.UUID(*b.OwnerId)
	}
	in.Trust = trustOf(b)
	created, err := h.hooks.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateAssistantHook201JSONResponse(toHook(created)), nil
}

// DeleteAssistantHook implements api.StrictServerInterface.
func (h *Handlers) DeleteAssistantHook(ctx context.Context, r api.DeleteAssistantHookRequestObject) (api.DeleteAssistantHookResponseObject, error) {
	if err := h.hooks.Delete(ctx, uuid.UUID(r.HookId)); err != nil {
		return nil, err
	}
	return api.DeleteAssistantHook204Response{}, nil
}

// ListAssistantConfirmations implements api.StrictServerInterface.
func (h *Handlers) ListAssistantConfirmations(
	ctx context.Context, _ api.ListAssistantConfirmationsRequestObject,
) (api.ListAssistantConfirmationsResponseObject, error) {
	list, err := h.hooks.Confirmations(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.AssistantConfirmation, len(list))
	for i, c := range list {
		items[i] = toConfirmation(c)
	}
	return api.ListAssistantConfirmations200JSONResponse{Items: items}, nil
}

// DecideAssistantConfirmation implements api.StrictServerInterface.
func (h *Handlers) DecideAssistantConfirmation(
	ctx context.Context, r api.DecideAssistantConfirmationRequestObject,
) (api.DecideAssistantConfirmationResponseObject, error) {
	id := uuid.UUID(r.ConfirmationId)
	var c runs.Confirmation
	var err error
	switch {
	case r.Body.Answer != nil && !r.Body.Confirm:
		err = fmt.Errorf("%w: answer: only with confirm true", assistant.ErrInvalidInput)
	case r.Body.Answer != nil && r.Body.ReadChannel != nil && *r.Body.ReadChannel:
		err = fmt.Errorf("%w: readChannel: not with an answer", assistant.ErrInvalidInput)
	case r.Body.Answer != nil:
		c, err = h.hooks.Answer(ctx, id, r.Body.CallHash, *r.Body.Answer)
	default:
		c, err = h.hooks.Decide(ctx, id, r.Body.CallHash, r.Body.Confirm, r.Body.ReadChannel != nil && *r.Body.ReadChannel, alwaysOf(r.Body))
	}
	if err != nil {
		return nil, err
	}
	return api.DecideAssistantConfirmation200JSONResponse(toConfirmation(c)), nil
}

func toHook(k hooks.Hook) api.AssistantHook {
	out := api.AssistantHook{
		Id: types.UUID(k.ID), Scope: api.AgentScopeOf(k.Scope), Name: k.Name, Action: api.AssistantHookAction(k.Action),
		Type: api.AssistantHookType(k.Type()), Phase: api.AssistantHookPhase(k.Phase()), Events: []api.AssistantHookEvents{hooks.EventToolsCall},
		Tools: orEmpty(k.Tools), Targets: orEmpty(k.Targets), Priority: k.Priority, Mode: api.AssistantHookMode(k.Mode),
		CreatedBy: types.UUID(k.CreatedBy), CreatedAt: k.CreatedAt,
	}
	if k.OwnerID != (uuid.UUID{}) {
		out.OwnerId = new(types.UUID(k.OwnerID))
	}
	if k.Pattern != "" {
		out.Pattern = new(k.Pattern)
	}
	if k.MaxChars != 0 {
		out.MaxChars = new(k.MaxChars)
	}
	withTrust(&out, k.Trust)
	return out
}

func toConfirmation(c runs.Confirmation) api.AssistantConfirmation {
	out := api.AssistantConfirmation{
		Id: types.UUID(c.ID), AssistantId: types.UUID(c.Job.AssistantID), ChannelId: types.UUID(c.Job.ChannelID), ReplyId: types.UUID(c.Job.ReplyID),
		Tool: c.Call.Name, Input: c.Call.Input, CallHash: c.Call.Hash(), Target: c.Target, State: api.AssistantConfirmationState(c.State),
		CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt, ReadsChannel: c.ReadsChannel, ReadGranted: c.ReadGranted,
	}
	if out.Input == nil {
		out.Input = map[string]any{}
	}
	if c.Job.ThreadRootID != (uuid.UUID{}) {
		out.ThreadRootId = new(types.UUID(c.Job.ThreadRootID))
	}
	if c.Answer != "" {
		out.Answer = new(c.Answer)
	}
	if c.Ask.Reason != "" {
		out.Ask = new(toAsk(c.Ask))
	}
	return out
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
