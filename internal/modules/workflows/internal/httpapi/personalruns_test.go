// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// An export gives a run's text and answers to whoever typed them and to
// nobody else the run names: not to who acts for a workflow another one
// started, nor to whom an answer names.
func TestAnExportedRunGivesItsTextOnlyToWhoTypedIt(t *testing.T) {
	ann, bob := uuid.NewV7(), uuid.NewV7()
	parent := workflows.Run{Trigger: "command", TriggerKey: "command:1", StartedBy: ann, Data: map[string]string{
		"trigger.person": ann.String(), "trigger.text": "hello",
	}}
	started := func(onlyTyped bool) workflows.Run {
		data := parent.HandOn("hello", onlyTyped)
		data["trigger.person"], data["trigger.text"] = bob.String(), "hello"
		return workflows.Run{Trigger: "command", TriggerKey: workflows.StartedPrefix + "1", Data: data}
	}
	form := workflows.Run{Trigger: "form", TriggerKey: "form:1", Data: map[string]string{
		"trigger.person": ann.String(), "trigger.values.day": "Monday",
	}}
	poll := workflows.Run{Trigger: "poll", TriggerKey: "poll:1", Data: map[string]string{"trigger.author": ann.String(), "trigger.options": "Tea, Milk"}}
	workflows.Names(form.Data, bob.String())
	for name, c := range map[string]struct {
		run     workflows.Run
		who     uuid.UUID
		as      []api.ExportedWorkflowRunAs
		text    string
		options string
		answers map[string]string
	}{
		"who typed the command":              {parent, ann, []api.ExportedWorkflowRunAs{"starter"}, "hello", "", nil},
		"who typed what was handed on":       {started(true), ann, []api.ExportedWorkflowRunAs{"involved"}, "hello", "", nil},
		"who acts for the starting workflow": {started(true), bob, []api.ExportedWorkflowRunAs{"starter"}, "", "", nil},
		"a text with others' words":          {started(false), ann, []api.ExportedWorkflowRunAs{"involved"}, "", "", nil},
		"who answered the form":              {form, ann, []api.ExportedWorkflowRunAs{"starter"}, "", "", map[string]string{"day": "Monday"}},
		"who posted the poll":                {poll, ann, []api.ExportedWorkflowRunAs{"author"}, "", "Tea, Milk", nil},
		"whom a step names":                  {form, bob, []api.ExportedWorkflowRunAs{"involved"}, "", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := exportedRun(c.run, c.who)
			text, options, answers := "", "", map[string]string(nil)
			if got.Text != nil {
				text = *got.Text
			}
			if got.Options != nil {
				options = *got.Options
			}
			if got.Answers != nil {
				answers = *got.Answers
			}
			if !slices.Equal(got.As, c.as) || text != c.text || options != c.options || !maps.Equal(answers, c.answers) {
				t.Errorf("as %v, text %q, options %q, answers %v", got.As, text, options, answers)
			}
		})
	}
}
