// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// EventType names what changed, in the past tense.
type EventType string

// The changes other screens hear of; the web app maps them to the
// queries it refetches (web/src/realtime/).
const (
	SkillUpdated EventType = "skill.updated"
	AIKeyUpdated EventType = "ai_key.updated"
	// AnswerRated: a person rated an answer or took the rating back; it
	// goes to them alone.
	AnswerRated EventType = "answer.rated"
	// ResultsUpdated: an assistant's results per version changed, by a
	// rating; it goes to whoever manages the assistant and names no answer.
	ResultsUpdated EventType = "assistant_results.updated"
	// EvaluationSetUpdated and EvaluationUpdated: an assistant's saved
	// questions, or a comparison of two of its versions, changed.
	EvaluationSetUpdated EventType = "evaluation_set.updated"
	EvaluationUpdated    EventType = "evaluation.updated"
	// EventRuleUpdated: an event rule of a channel was created, changed or
	// removed; it goes to the channel's topic, whose readers list its rules.
	EventRuleUpdated EventType = "event_rule.updated"
	// AssistantsChanged: an assistant was created or its settings changed
	// (model, instructions, default); it goes to everyone signed in, who
	// list the assistants. A new name or a disabled one is identity's
	// profile.updated.
	AssistantsChanged EventType = "assistants.changed"
	// HookChanged: a hook was created or removed; it goes to whoever manages
	// its scope (skills.Service.Audience).
	HookChanged EventType = "hook.changed"
	// BillingChanged: the billing policy, a person's limit or the search
	// model changed; it goes to the admins.
	BillingChanged EventType = "billing.changed"
	// UsageChanged: a run ended and its cost counts; it goes to the admins
	// and the person who asked, who read the usage.
	UsageChanged EventType = "ai_usage.changed"
	// InstructionsChanged: the organization's instructions for every
	// assistant changed; it goes to everyone signed in, who read them.
	InstructionsChanged EventType = "assistant_instructions.changed"
	// SkillProposalUpdated: an assistant proposed a skill or a change to
	// one, or a person accepted or rejected the proposal; it goes to the
	// people told of it, as notify's one event of what waits for a person
	// (listProposals).
	SkillProposalUpdated EventType = waiting.EventChanged
	// TrustPolicyChanged: the organization's caps on always-allow rules
	// changed; it goes to everyone signed in, whose cards and rules follow
	// them.
	TrustPolicyChanged EventType = "assistant_trust_policy.changed"
)

// Event tells whoever manages a skill, an AI key or an
// assistant's feedback that it changed: it was created, replaced,
// approved, limited, connected, rated, answered or deleted. It carries
// the thing's id, scope and owner, never its content, and goes into the
// outbox in the change's transaction, once per topic.
// A change without topics goes nowhere.
type Event struct {
	Type  EventType
	ID    uuid.UUID
	Scope string
	// OwnerID is the channel, person or assistant; zero for the
	// organization's.
	OwnerID uuid.UUID
	// Topics are the realtime channels (chat.UserTopic, chat.ChannelTopic).
	Topics []string
}

// publicScope is a stored scope as the API names it (api.AgentScope): an
// agent's is stored as assistant. The domain does not import the API's
// types (depguard), so the one renamed value is named here.
func publicScope(stored string) string {
	if stored == "assistant" {
		return "agent"
	}
	return stored
}

// idKeys name the id of each event in its payload.
var idKeys = map[EventType]string{
	SkillUpdated: "skillId", AIKeyUpdated: "keyId", SkillProposalUpdated: "proposalId",
	AnswerRated: "answerId", ResultsUpdated: "assistantId", EvaluationSetUpdated: "setId", EvaluationUpdated: "evaluationId", EventRuleUpdated: "ruleId",
	AssistantsChanged: "assistantId", HookChanged: "hookId", UsageChanged: "runId",
}

// Payload is the change as the browser receives it:
// {"type":"skill.updated","skillId":"…","scope":"channel","ownerId":"…"}.
// The scope is named as the API names it (AgentScope): agent, not the
// stored assistant.
func (c Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(c.Type)}
	if idKey, ok := idKeys[c.Type]; ok {
		out[idKey] = c.ID.String()
	}
	if c.Scope != "" {
		out["scope"] = publicScope(c.Scope)
	}
	if c.OwnerID != (uuid.UUID{}) {
		out["ownerId"] = c.OwnerID.String()
	}
	return json.Marshal(out, json.Deterministic(true))
}
