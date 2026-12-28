// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "uuid"

// How long an agent step waits for an agent that runs outside, in minutes:
// when it names nothing, and at the least and most. The most is fixed for
// everyone: the agent's read handle lives as long (invocations.MaxStepWait).
const (
	AgentWaitDefault = 24 * 60
	AgentWaitMin     = 5
	AgentWaitMax     = 7 * 24 * 60
)

// agentKind asks an agent, hosted in Aiyori or running outside.
var agentKind = Kind{Name: "agent", Fields: []Field{
	{Name: "agentId", Type: FieldAgent, Required: true,
		Doc: "the agent that answers: one that runs in Aiyori, or one that runs outside (runtime external), which is a member of the place or may be asked there"},
	placeField,
	{Name: "instruction", Type: FieldText, Required: true, Max: 4000,
		Doc: "what the agent is to do; the only text that instructs an agent in Aiyori. An agent outside gets it as a message in the place that mentions it, " +
			"which everyone there reads, its values after it as marked material"},
	{Name: "deadlineMinutes", Type: FieldNumber, Min: AgentWaitMin, Max: AgentWaitMax,
		Doc: "how long to wait for an agent that runs outside; a day (1440) when absent. Without an answer by then the step fails (agentTimedOut). " +
			"An agent in Aiyori has an hour, whatever this says"},
	{Name: "reads", Type: FieldPlace, Only: "person",
		Doc: "a channel the agent reads beside its place: its newest messages, as the workflow's person may read them " +
			"when the step runs; only a person's own workflow, as a recurring task read one. Not for an agent that runs outside"},
	threadField,
}, Results: map[string]ValueType{"message": ValueMessage, "text": ValueText}}

func agentStep(id string, n node) AgentStep {
	text, _ := n.fields["agentId"].(string)
	agent, _ := uuid.Parse(text)
	return AgentStep{ID: id, AgentID: agent}
}
