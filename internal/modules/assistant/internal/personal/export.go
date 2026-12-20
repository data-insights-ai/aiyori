// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

func aiKey(k AIKey) api.ExportedAiProvider {
	return api.ExportedAiProvider{Provider: k.Provider, Last4: k.Last4, MonthlyLimitUsd: k.MonthlyLimitUSD, CreatedAt: k.CreatedAt}
}

func skill(s Skill) api.ExportedSkill {
	files := make([]api.SkillFileInfo, len(s.Files))
	for i, f := range s.Files {
		files[i] = api.SkillFileInfo{Path: f.Path, Size: f.Size}
	}
	return api.ExportedSkill{
		Name: s.Name, Description: s.Description, Network: api.SkillNetwork(s.Network), Digest: s.Digest, Approved: s.Approved,
		Body: s.Body, Files: files, CreatedAt: s.CreatedAt,
	}
}
func skillProposal(p SkillProposal) api.ExportedSkillProposal {
	files := make([]api.SkillFileInfo, len(p.Files))
	for i, f := range p.Files {
		files[i] = api.SkillFileInfo{Path: f.Path, Size: f.Size}
	}
	out := api.ExportedSkillProposal{
		Scope: api.AgentScopeOf(p.Scope), Name: p.Name, Reason: p.Reason, Digest: p.Digest, Body: p.Body, Files: files, CreatedAt: p.CreatedAt,
	}
	if p.SkillID != (uuid.UUID{}) {
		out.SkillId = new(types.UUID(p.SkillID))
	}
	return out
}

func aiRule(r AIRule) api.ExportedAiRule {
	out := api.ExportedAiRule{
		Name: r.Name, Action: api.AssistantHookAction(r.Action), Tools: r.Tools, Targets: r.Targets, Priority: r.Priority,
		Mode: api.ExportedAiRuleMode(r.Mode), CreatedAt: r.CreatedAt,
	}
	if r.Pattern != "" {
		out.Pattern = &r.Pattern
	}
	if r.MaxChars > 0 {
		out.MaxChars = &r.MaxChars
	}
	if r.Level != "" {
		out.Level, out.ChannelId, out.ExpiresAt = new(api.AssistantTrustLevel(r.Level)), optional(r.ChannelID), r.ExpiresAt
		out.Unattended, out.CallsPerHour, out.ExternalPerHour = new(r.Unattended), new(r.CallsPerHour), new(r.ExternalPerHour)
	}
	return out
}

func aiConfirmation(c runs.Confirmation) api.AssistantConfirmation {
	input := c.Call.Input
	if input == nil {
		input = map[string]any{}
	}
	out := api.AssistantConfirmation{
		Id: types.UUID(c.ID), AssistantId: types.UUID(c.Job.AssistantID), ChannelId: types.UUID(c.Job.ChannelID),
		ReplyId: types.UUID(c.Job.ReplyID), ThreadRootId: optional(c.Job.ThreadRootID), Tool: c.Call.Name, Input: input,
		Target: c.Target, State: api.AssistantConfirmationState(c.State), CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt,
	}
	if c.Answer != "" {
		out.Answer = new(c.Answer)
	}
	return out
}

func aiSummary(s summaries.Summary) api.ConversationSummary {
	return api.ConversationSummary{
		AssistantId: types.UUID(s.AssistantID), ChannelId: types.UUID(s.ChannelID), Text: s.Text, Messages: len(s.Messages),
		ThroughId: types.UUID(s.Through), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

// aiEventRule is an event rule the person set or that names them.
func aiEventRule(r AIEventRule) api.ExportedAiEventRule {
	out := api.ExportedAiEventRule{
		ChannelId: types.UUID(r.ChannelID), AssistantId: types.UUID(r.AssistantID), Name: r.Name, Kind: api.AssistantEventRuleKind(r.Kind),
		Words: r.Words, CreatedByMe: r.CreatedByMe, NamesMe: r.NamesMe, Paused: r.Paused, CreatedAt: r.CreatedAt,
	}
	if out.Words == nil {
		out.Words = []string{}
	}
	if r.Pattern != "" {
		out.Pattern = &r.Pattern
	}
	if r.Instruction != "" {
		out.Instruction = &r.Instruction
	}
	if r.AfterMinutes > 0 {
		out.AfterMinutes = &r.AfterMinutes
	}
	return out
}
