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

// GetAssistantTrustPolicy implements api.StrictServerInterface.
func (h *Handlers) GetAssistantTrustPolicy(ctx context.Context, _ api.GetAssistantTrustPolicyRequestObject) (api.GetAssistantTrustPolicyResponseObject, error) {
	p, err := h.hooks.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAssistantTrustPolicy200JSONResponse(toPolicy(p)), nil
}

// SetAssistantTrustPolicy implements api.StrictServerInterface.
func (h *Handlers) SetAssistantTrustPolicy(ctx context.Context, r api.SetAssistantTrustPolicyRequestObject) (api.SetAssistantTrustPolicyResponseObject, error) {
	b := r.Body
	in := hooks.Policy{
		MaxLevels: map[string]runs.Level{}, Blanket: b.Blanket, InternalMailOnly: b.InternalMailOnly, InternalDomains: b.InternalDomains,
		RuleDays: b.RuleDays, CallsPerHour: b.CallsPerHour, ExternalPerHour: b.ExternalPerHour, Unattended: b.Unattended,
	}
	for g, l := range b.MaxLevels {
		in.MaxLevels[g] = runs.Level(l)
	}
	p, err := h.hooks.SetPolicy(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.SetAssistantTrustPolicy200JSONResponse(toPolicy(p)), nil
}

func toPolicy(p hooks.Policy) api.AssistantTrustPolicy {
	out := api.AssistantTrustPolicy{
		MaxLevels: map[string]api.AssistantTrustPolicyMaxLevels{}, Blanket: p.Blanket, InternalMailOnly: p.InternalMailOnly,
		InternalDomains: orEmpty(p.InternalDomains), RuleDays: p.RuleDays, CallsPerHour: p.CallsPerHour, ExternalPerHour: p.ExternalPerHour,
		Unattended: p.Unattended,
	}
	for g, l := range p.MaxLevels {
		out.MaxLevels[g] = api.AssistantTrustPolicyMaxLevels(l)
	}
	return out
}

// trustOf is what a request's trust rule holds besides its tools and
// targets.
func trustOf(b *api.AssistantHookRequest) hooks.Trust {
	t := hooks.Trust{
		Unattended: maybe.Value(b.Unattended), CallsPerHour: maybe.Value(b.CallsPerHour), ExternalPerHour: maybe.Value(b.ExternalPerHour), ExpiresAt: b.ExpiresAt,
	}
	if b.Level != nil {
		t.Level = runs.Level(*b.Level)
	}
	if b.ChannelId != nil {
		t.ChannelID = uuid.UUID(*b.ChannelId)
	}
	for _, g := range maybe.Value(b.Guards) {
		t.Guards = append(t.Guards, string(g))
	}
	return t
}

// withTrust adds a trust rule's level and caps to its view.
func withTrust(out *api.AssistantHook, t hooks.Trust) {
	if t.Level == "" {
		return
	}
	out.Level = new(api.AssistantTrustLevel(t.Level))
	if t.ChannelID != (uuid.UUID{}) {
		out.ChannelId = new(types.UUID(t.ChannelID))
	}
	out.Unattended, out.ExpiresAt = new(t.Unattended), t.ExpiresAt
	out.CallsPerHour, out.ExternalPerHour = new(t.CallsPerHour), new(t.ExternalPerHour)
	if len(t.Guards) > 0 {
		guards := make([]api.AssistantGuard, len(t.Guards))
		for i, g := range t.Guards {
			guards[i] = api.AssistantGuard(g)
		}
		out.Guards = &guards
	}
}

// alwaysOf is the level a decision chooses besides its yes; nil for none.
func alwaysOf(b api.AssistantConfirmationAcceptance) *hooks.Always {
	if b.Always == nil {
		return nil
	}
	return &hooks.Always{Level: runs.Level(b.Always.Level), Targets: maybe.Value(b.Always.Targets), Unattended: maybe.Value(b.Always.Unattended)}
}

func toAsk(a runs.Ask) api.AssistantConfirmationAsk {
	out := api.AssistantConfirmationAsk{
		Reason: api.AssistantConfirmationAskReason(a.Reason), Levels: []api.AssistantTrustLevel{}, Destinations: []api.AssistantDestination{},
	}
	for _, l := range a.Levels {
		out.Levels = append(out.Levels, api.AssistantTrustLevel(l))
	}
	for _, d := range a.Destinations {
		out.Destinations = append(out.Destinations, api.AssistantDestination{Kind: api.AssistantDestinationKind(d.Kind), Value: d.Value, Known: d.Known})
	}
	if a.JudgeReason != "" {
		out.JudgeReason = new(a.JudgeReason)
	}
	if a.Guard != "" {
		out.Guard = new(api.AssistantGuard(a.Guard))
	}
	if a.Group != "" {
		out.Group = new(a.Group)
	}
	return out
}
