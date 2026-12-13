// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Rules is the assistant part's view of the assistants' rules: a person's own
// rules and confirmations and the event rules that name them for the
// export, and their deletion with the account.
type Rules struct {
	Hooks  *hooks.Service
	Events *rules.Service
}

// RulesOf implements AIRules.
func (a Rules) RulesOf(ctx context.Context, userID uuid.UUID) ([]AIRule, []runs.Confirmation, error) {
	data, err := a.Hooks.PersonalDataOf(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	out := make([]AIRule, len(data.Rules))
	for i, h := range data.Rules {
		out[i] = AIRule{
			Name: h.Name, Action: string(h.Action), Tools: h.Tools, Targets: h.Targets, Pattern: h.Pattern,
			MaxChars: h.MaxChars, Priority: h.Priority, Mode: string(h.Mode), CreatedAt: h.CreatedAt,
			Level: string(h.Trust.Level), ChannelID: h.Trust.ChannelID, Unattended: h.Trust.Unattended,
			CallsPerHour: h.Trust.CallsPerHour, ExternalPerHour: h.Trust.ExternalPerHour, ExpiresAt: h.Trust.ExpiresAt,
		}
	}
	return out, data.Confirmations, nil
}

// EventRulesOf implements AIRules.
func (a Rules) EventRulesOf(ctx context.Context, userID uuid.UUID) ([]AIEventRule, error) {
	list, err := a.Events.RulesOfPerson(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]AIEventRule, len(list))
	for i, r := range list {
		out[i] = AIEventRule{
			ChannelID: r.ChannelID, AssistantID: r.AssistantID, Name: r.Name, Kind: string(r.Kind), Words: r.Words, Pattern: r.Pattern,
			Instruction: r.Instruction, AfterMinutes: r.AfterMinutes, CreatedByMe: r.CreatedBy == userID, NamesMe: r.SenderID == userID,
			Paused: r.Paused, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// EraseVisitorRules implements AIRules.
func (a Rules) EraseVisitorRules(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) error {
	return a.Events.EraseVisitor(ctx, userID, channels)
}

// EraseRules implements AIRules.
func (a Rules) EraseRules(ctx context.Context, userID uuid.UUID) error {
	return errors.Join(a.Hooks.ErasePerson(ctx, userID), a.Events.ErasePerson(ctx, userID))
}
