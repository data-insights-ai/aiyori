// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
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
