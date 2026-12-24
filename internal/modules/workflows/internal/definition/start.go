// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "uuid"

// startKind starts another workflow whose trigger is a command, as if
// this one's owner had typed it (docs/explanation/workflows.md, "Steps").
// Which one is written in the definition, never a value of the run.
var startKind = Kind{Name: "start", Fields: []Field{
	{Name: "workflowId", Type: FieldWorkflow, Required: true, Doc: "the workflow to start, one whose trigger is a command"},
	{Name: "text", Type: FieldText, Max: 4000, Doc: "the command's text, which the started run reads as trigger.text"},
	{Name: "waitForEnd", Type: FieldBoolean, Doc: "wait until the started run ended; go on at once when absent"},
	{Name: "deadlineMinutes", Type: FieldNumber, Min: 5, Max: 43200, Doc: "with waitForEnd, stop waiting after N minutes; 7 days when absent"},
}, Results: map[string]ValueType{"outcome": ValueChoice, "timedOut": ValueYesNo},
	ResultValues: map[string][]string{"outcome": {"succeeded", "failed", "canceled", "skipped"}}, check: checkStart}

// StartedBy are the workflows a stored definition's start steps start.
func StartedBy(raw []byte) []uuid.UUID {
	started := Check(raw).Workflows
	out := make([]uuid.UUID, len(started))
	for i, n := range started {
		out[i] = n.ID
	}
	return out
}

// checkStart allows a deadline only on a step that waits, as checkEntry,
// and records the text, which the started workflow may hand to a tool.
func checkStart(n node, c *checker) {
	_, deadline := n.fields["deadlineMinutes"]
	if waits, _ := n.fields["waitForEnd"].(bool); deadline && !waits {
		c.add(n.path+"/deadlineMinutes", CodeDeadlineWithWait, nil)
	}
	if text, _ := n.fields["text"].(string); text != "" {
		c.out.Inputs = append(c.out.Inputs, Text{Path: n.path + "/text", Text: text})
	}
}
