// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Version is a saved version of an assistant's settings as an evaluation
// calls it (internal/modules/assistant/internal/feedback).
type Version struct {
	Provider     string
	Model        string
	Instructions string
}

// evaluationAsker is how the people part names who asks an evaluation's
// question: a role, not a person's name, so both sides read the same
// question from the same asker and differ only by their version.
const evaluationAsker = "your owner"

// EvaluationAsk is one example question of an evaluation: the evaluation
// stands as the conversation, so its asker's ref is the same for both
// sides and every question, and the cached prefix holds.
type EvaluationAsk struct {
	EvaluationID uuid.UUID
	// AskerID is who the run names as asking: the owner, or for an
	// organization's assistant the assistant.
	AskerID  uuid.UUID
	Question string
	At       time.Time
}

// EvaluationCall answers an example question of an evaluation as the
// assistant named name would in a direct conversation, with org, the
// organization's instructions, v's instructions and model and without
// tools: Aiyori's rules first, the question as the conversation's only
// message (its author a ref, as in every call), then the people part,
// outside the cached prefix. The breakpoints are the system prompt and
// the question: two of the four.
// The secret is the caller's to add.
func EvaluationCall(name string, v Version, org string, ask EvaluationAsk, maxTokens int) runs.Call {
	ref := runs.RefOf(ask.EvaluationID, ask.AskerID)
	q := runs.Part(runs.Line{ID: "question", Author: ref, Kind: string(identity.KindPerson), At: ask.At, Text: ask.Question})
	q.Cache = true
	people := runs.Part(map[string][]runs.Listed{"people": {{Ref: ref, Name: evaluationAsker, Kind: string(identity.KindPerson), LastWrote: ask.At}}})
	return runs.Call{
		Provider: v.Provider, Model: v.Model, System: runs.System(name, runs.Instructions{Organization: org, Owner: v.Instructions}, runs.TriggerEvaluation),
		Messages: []runs.Message{q, people}, Cache: runs.CacheShort, MaxTokens: maxTokens,
	}
}
