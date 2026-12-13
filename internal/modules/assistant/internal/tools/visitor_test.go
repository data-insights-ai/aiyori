// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// targeting is a tool whose calls name the messages of their input.
func targeting() Tool {
	return Tool{Prepare: func(_ context.Context, c *runs.ToolCall) (ToolArgs, error) {
		var targets []string
		for _, m := range c.Input["messages"].([]string) {
			targets = append(targets, "messages/"+m)
		}
		_, reads := c.Input["reads"]
		return ToolArgs{Targets: append(targets, "channels/x"), AsksRead: reads}, nil
	}}
}

// A visitor keeps no tool that acts later, shows a form, proposes (for
// the record or a skill) or searches, nor a script whose skill reads the
// API; and
// every other tool (read_thread, a script's inputs, a reminder's message)
// refuses a message after the ask, its own answer aside, and reads
// replies only up to the ask.
func TestAVisitorsToolsStopAtTheAsk(t *testing.T) {
	before, asked, answer, after := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	j := chat.AnswerJob{MessageID: asked, ReplyID: answer}
	set := map[string]Tool{
		"react": {}, ProposeTool: {}, ProposeSkillTool: {}, showFormTool: {}, scheduleFollowUpTool: {}, scheduleTaskTool: {}, SearchTool: {},
		runScriptTool: targeting(), createReminderTool: targeting(), "read_thread": targeting(),
	}
	ForVisitor(set, j)
	if len(set) != 3 {
		t.Fatalf("kept %v", set)
	}
	for name, tool := range set {
		for _, ok := range [][]string{{before.String()}, {asked.String(), answer.String()}} {
			p, err := tool.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"messages": ok}})
			if err != nil || p.before != runs.NextID(asked) {
				t.Errorf("%s on %v: %+v, %v", name, ok, p, err)
			}
		}
		_, err := tool.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"messages": []string{before.String(), after.String()}}})
		if !errors.Is(err, ErrOutside) {
			t.Errorf("%s reads a later message: %v", name, err)
		}
	}
	// A script whose skill reads the API would read the whole conversation
	// with its run key.
	_, err := set[runScriptTool].Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"messages": []string{before.String()}, "reads": true}})
	if !errors.Is(err, ErrOutside) {
		t.Errorf("a script that reads the API runs: %v", err)
	}
}
