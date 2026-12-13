// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	types "github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/capabilities"
)

// GetAssistantCapabilities implements api.StrictServerInterface.
func (h *Handlers) GetAssistantCapabilities(
	ctx context.Context, r api.GetAssistantCapabilitiesRequestObject,
) (api.GetAssistantCapabilitiesResponseObject, error) {
	var channel uuid.UUID
	if r.Params.ChannelId != nil {
		channel = uuid.UUID(*r.Params.ChannelId)
	}
	v, err := h.capabilities.View(ctx, uuid.UUID(r.AssistantId), channel)
	if err != nil {
		return nil, err
	}
	return api.GetAssistantCapabilities200JSONResponse(toCapabilities(v)), nil
}

func toCapabilities(v capabilities.View) api.AssistantCapabilities {
	out := api.AssistantCapabilities{
		AssistantId: types.UUID(v.AssistantID), Instructions: v.Instructions,
		AiyoriRules: make([]api.AiyoriRule, len(v.Rules)), Switches: make([]api.CapabilitySwitch, len(v.Switches)),
		Skills: make([]api.CapabilitySkill, len(v.Skills)), Connectors: make([]api.CapabilityConnector, len(v.Connectors)),
		Rules: make([]api.CapabilityRule, len(v.Hooks)), Withheld: make([]api.AssistantCapabilitiesWithheld, len(v.Withheld)),
	}
	out.OrganizationInstructions.Present = v.OrganizationInstructions
	if v.ChannelID != (uuid.UUID{}) {
		out.ChannelId = new(types.UUID(v.ChannelID))
	}
	for i, r := range v.Rules {
		out.AiyoriRules[i] = api.AiyoriRule{Id: api.AiyoriRuleId(r.ID), Text: r.Text}
	}
	for i, s := range v.Switches {
		out.Switches[i] = api.CapabilitySwitch{Name: api.CapabilitySwitchName(s.Name), Active: s.Active, Reason: api.CapabilityReason(s.Reason)}
	}
	for i, s := range v.Skills {
		out.Skills[i] = api.CapabilitySkill{
			Id: types.UUID(s.ID), Name: s.Name, Description: s.Description, Scope: api.SkillScope(s.Scope), Approved: s.Approved,
			Active: s.Reason == capabilities.Active, Reason: api.CapabilityReason(s.Reason),
		}
	}
	for i, c := range v.Connectors {
		accounts := make([]api.CapabilityAccount, len(c.Mine))
		for j, m := range c.Mine {
			accounts[j] = api.CapabilityAccount{Account: m.Account, Accesses: append([]string{}, m.Accesses...)}
		}
		out.Connectors[i] = api.CapabilityConnector{
			ServerId: types.UUID(c.Server.ID), Title: c.Server.Title, Kind: api.CapabilityConnectorKind(c.Server.Kind),
			Active: c.Reason == capabilities.Active, Reason: api.CapabilityReason(c.Reason), Accounts: accounts,
		}
	}
	for i, h := range v.Hooks {
		out.Rules[i] = api.CapabilityRule{
			Scope: api.CapabilityRuleScope(h.Scope), Action: api.CapabilityRuleAction(h.Action),
			Tools: append([]string{}, h.Tools...), Active: h.Reason == capabilities.Active, Reason: api.CapabilityReason(h.Reason),
		}
		if h.Full {
			out.Rules[i].Id, out.Rules[i].Name = new(types.UUID(h.ID)), new(h.Name)
		}
		if h.Trust.Level != "" {
			out.Rules[i].Level = new(api.AssistantTrustLevel(h.Trust.Level))
		}
	}
	for i, w := range v.Withheld {
		out.Withheld[i] = api.AssistantCapabilitiesWithheld(w)
	}
	return out
}
