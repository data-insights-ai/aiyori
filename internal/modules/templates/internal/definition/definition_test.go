// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// standup uses each kind of field: text, a typed whole value, a list
// item, a place and the template's assistant, beside a run's references.
const standup = `{
 "id": "daily-standup", "version": 1,
 "texts": {"en": {"title": "Daily standup", "summary": "Asks, then sums up.",
   "parameters": {"channel": "Channel", "days": "Days", "at": "Time", "zone": "Time zone", "questions": "Questions"}}},
 "parameters": [
  {"name": "channel", "type": "channel", "example": "Team"},
  {"name": "days", "type": "weekdays", "example": ["mon", "fri"]},
  {"name": "at", "type": "timeOfDay", "example": "09:00"},
  {"name": "zone", "type": "timeZone", "example": "Europe/Vienna"},
  {"name": "questions", "type": "text", "maxLength": 500, "example": "What blocks you?"}],
 "parts": [
  {"kind": "agent", "displayName": "Standup", "instructions": "Ask: {{params.questions}} Keep {{trigger.x}}."},
  {"kind": "membership", "channelId": "{{params.channel}}"},
  {"kind": "workflow", "scope": "channel", "channelId": "{{params.channel}}", "name": "Standup at {{ params.at }}", "definition": {
   "trigger": {"kind": "schedule", "times": ["{{params.at}}"], "weekdays": "{{params.days}}", "timeZone": "{{params.zone}}"},
   "steps": [
    {"id": "ask", "kind": "post", "text": "{{params.questions}} ({{trigger.time}})"},
    {"id": "sum", "kind": "agent", "agentId": {"example": "Standup"}, "instruction": "Sum up {{steps.ask.message}}."}]}}]}`

func catalog() definition.Catalog {
	return definition.NewCatalog(workflows.NewService(workflows.Ports{}).Kinds())
}

func check(t *testing.T, raw string) (definition.Definition, []definition.Problem) {
	t.Helper()
	return definition.Check([]byte(raw), catalog())
}

func TestAWellWrittenDefinitionHasNoProblem(t *testing.T) {
	d, problems := check(t, standup)
	if len(problems) != 0 || d.ID != "daily-standup" || d.Version != 1 || len(d.Parameters) != 5 || len(d.Parts) != 3 {
		t.Fatalf("checked %+v %+v", d, problems)
	}
}

// Each change of standup is one problem at its field.
func TestTheCheckNamesEachProblemAtItsField(t *testing.T) {
	const (
		flow = "/parts/2/definition/"
		anID = "0190a1b2-0000-7000-8000-000000000000"
		two  = definition.CodeAgentPart
	)
	for name, c := range map[string]struct {
		from, to string
		path     string
		code     workflows.Code
	}{
		"unknown field":                 {`"version": 1,`, `"version": 1, "color": "red",`, "/color", workflows.CodeUnknownField},
		"placeholder without parameter": {`Keep {{trigger.x}}`, `Keep {{params.mood}}`, "/parts/0/instructions", definition.CodeUnknownParameter},
		"unused parameter":              {`"{{params.questions}} ({{trigger.time}})"`, `"Morning ({{trigger.time}})"`, "", ""},
		"wrong type in a typed field":   {`"times": ["{{params.at}}"]`, `"times": ["{{params.zone}}"]`, flow + "trigger/times/0", definition.CodeParameterType},
		"a typed field's part":          {`: "{{params.zone}}"}`, `: "Europe/{{params.zone}}"}`, flow + "trigger/timeZone", definition.CodeParameterType},
		"an id where a place goes":      {`"channelId": "{{params.channel}}"}`, `"channelId": "` + anID + `"}`, "/parts/1/channelId", definition.CodeParameterType},
		"a place where text goes":       {`Ask: {{params.questions}}`, `Ask in {{params.channel}}`, "/parts/0/instructions", definition.CodeParameterType},
		"a parameter where none goes":   {`"id": "ask"`, `"id": "{{params.questions}}"`, flow + "steps/0/id", definition.CodeNoParameter},
		"the assistant as an id":        {`{"example": "Standup"}`, `"` + anID + `"`, flow + "steps/1/agentId", definition.CodeTemplateAgent},
		"a second assistant":            {`{"kind": "membership",`, `{"kind": "agent", "displayName": "Two"}, {"kind": "membership",`, "/parts", two},
		"a broken example":              {`"example": "09:00"`, `"example": "9 o'clock"`, "/parameters/2/example", workflows.CodeTimeOfDay},
		"a label missing":               {`"zone": "Time zone", `, ``, "/texts/en/parameters/zone", workflows.CodeNeeded},
		"an example's reference":        {`: {{params.questions}} K`, `: {{x.{{params.questions}}}} K`, "/parameters/4/example", definition.CodeJoinedReference},
	} {
		raw := strings.Replace(standup, c.from, c.to, 1)
		if raw == standup {
			t.Fatalf("%s: %q is not in the definition", name, c.from)
		}
		_, problems := check(t, raw)
		if name == "unused parameter" {
			c.path, c.code = "/parameters/4", definition.CodeUnusedParameter
			raw = strings.Replace(raw, `{{params.questions}} Keep`, `Keep`, 1)
			_, problems = check(t, raw)
		}
		if len(problems) != 1 || problems[0].Path != c.path || problems[0].Code != c.code {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}

// Parameters and the template's agent go into the steps a step holds, and
// what only a run gives takes neither a parameter nor an id.
func TestTheCheckReadsNestedSteps(t *testing.T) {
	nested := strings.Replace(standup, `"instruction": "Sum up {{steps.ask.message}}."}`,
		`"instruction": "Sum up."},
    {"id": "both", "kind": "parallel", "branches": [
     {"steps": [{"id": "one", "kind": "agent", "agentId": {"example": "Standup"}, "instruction": "{{params.questions}}"}]},
     {"steps": [{"id": "two", "kind": "post", "text": "{{params.questions}}", "buttons": ["{{params.zone}}"], "onFailure": "recover",
      "recover": [{"id": "three", "kind": "agent", "agentId": {"example": "Standup"}, "instruction": "{{params.questions}}"}]}]}]},
    {"id": "again", "kind": "repeat", "everyMinutes": 60, "rounds": 2, "do": [{"id": "four", "kind": "post", "text": "{{params.questions}}"}]}`, 1)
	if _, problems := check(t, nested); len(problems) != 0 {
		t.Fatalf("nested steps: %+v", problems)
	}
	const steps = "/parts/2/definition/steps/"
	for name, c := range map[string]struct {
		from, to, path string
		code           workflows.Code
	}{
		"a parameter in a branch": {`"text": "{{params.questions}}", "buttons"`, `"text": "{{params.mood}}", "buttons"`,
			steps + "2/branches/1/steps/0/text", definition.CodeUnknownParameter},
		"a message by its id":    {`"rounds": 2`, `"untilPressed": "0190a1b2-0000-7000-8000-000000000000"`, steps + "3/untilPressed", workflows.CodeReference},
		"a parameter as message": {`"rounds": 2`, `"untilPressed": "{{params.zone}}"`, steps + "3/untilPressed", definition.CodeNoParameter},
	} {
		_, problems := check(t, strings.Replace(nested, c.from, c.to, 1))
		if !slices.ContainsFunc(problems, func(p definition.Problem) bool { return p.Path == c.path && p.Code == c.code }) {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}

func TestRenderingPutsInOnlyTheParameters(t *testing.T) {
	d, problems := check(t, standup)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	parts, problems := definition.Render(d, definition.Examples(d), catalog())
	if len(problems) != 0 || len(parts) != 3 {
		t.Fatalf("rendered %+v %+v", parts, problems)
	}
	if got := parts[0].Fields["instructions"]; got != "Ask: What blocks you? Keep {{trigger.x}}." {
		t.Errorf("a parameter in text: %q", got)
	}
	wf := parts[2].Fields
	def, _ := wf["definition"].(map[string]any)
	trigger, _ := def["trigger"].(map[string]any)
	steps, _ := def["steps"].([]any)
	ask, _ := steps[0].(map[string]any)
	if days, _ := trigger["weekdays"].([]any); !slices.Equal(days, []any{"mon", "fri"}) {
		t.Errorf("a typed whole value: %#v", trigger["weekdays"])
	}
	if times, _ := trigger["times"].([]any); len(times) != 1 || times[0] != "09:00" {
		t.Errorf("a list's item: %#v", trigger["times"])
	}
	if place, _ := wf["channelId"].(map[string]any); place["example"] != "Team" {
		t.Errorf("a place: %#v", wf["channelId"])
	}
	if ask["text"] != "What blocks you? ({{trigger.time}})" || wf["name"] != "Standup at 09:00" {
		t.Errorf("a run's reference stays as written: %q, %q", ask["text"], wf["name"])
	}
}

// A value never becomes a reference to a run's data.
func TestRenderingRefusesAValueWithTwoOpeningBraces(t *testing.T) {
	d, _ := check(t, standup)
	values := definition.Examples(d)
	values["questions"] = "{{trigger.text}}"
	parts, problems := definition.Render(d, values, catalog())
	if parts != nil || len(problems) != 1 || problems[0].Path != "/questions" || problems[0].Code != workflows.CodePlainText {
		t.Errorf("rendered %+v %+v", parts, problems)
	}
}

// A workflow part is applied once in each channel of a channels
// parameter.
func TestAWorkflowPartIsOnePerChosenChannel(t *testing.T) {
	raw := strings.Replace(standup, `{"name": "channel", "type": "channel", "example": "Team"}`,
		`{"name": "channel", "type": "channels", "example": ["Sales", "Support"]}`, 1)
	d, problems := check(t, raw)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	parts, _ := definition.Render(d, definition.Examples(d), catalog())
	var places []any
	for _, p := range parts {
		if p.Kind == definition.KindWorkflow && p.Index == 2 {
			places = append(places, p.Fields["channelId"].(map[string]any)["example"])
		}
	}
	if !slices.Equal(places, []any{"Sales", "Support"}) {
		t.Errorf("workflows in %v", places)
	}
}

// A whole field's value counts toward the render's bound like a text's:
// many steps that each take a list parameter are refused at the
// definition's own place, not at a parameter's.
func TestTheExamplesCannotRenderPastTheBound(t *testing.T) {
	label := strings.Repeat("x", 40)
	people := `[` + strings.Repeat(`"`+label+`",`, 9) + `"` + label + `"]`
	step := `{"id": "s%d", "kind": "ask", "people": "{{params.p}}", "question": "Q?", "actions": ["ok"]}`
	var steps []string
	for i := range 700 {
		steps = append(steps, strings.Replace(step, "%d", strconv.Itoa(i), 1))
	}
	raw := `{"id": "wide", "version": 1,
 "texts": {"en": {"title": "Wide", "summary": "Asks.", "parameters": {"p": "People", "c": "Channel"}}},
 "parameters": [{"name": "p", "type": "people", "example": ` + people + `}, {"name": "c", "type": "channel", "example": "Team"}],
 "parts": [{"kind": "agent", "displayName": "Wide", "instructions": "Help."},
  {"kind": "workflow", "scope": "channel", "channelId": "{{params.c}}", "name": "Wide", "definition": {
  "trigger": {"kind": "manual"}, "steps": [` + strings.Join(steps, ",") + `]}}]}`

	_, problems := check(t, raw)
	if len(problems) != 1 || problems[0].Code != workflows.CodeTooLarge || problems[0].Path != "" {
		t.Fatalf("got %+v, want one %s at the definition", problems, workflows.CodeTooLarge)
	}
}
