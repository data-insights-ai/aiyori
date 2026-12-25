// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const (
	asks  = `{"id":"q","kind":"post","text":"Done?","buttons":["Yes"]}`
	again = `{"id":"r","kind":"repeat","everyMinutes":30,"untilPressed":"{{steps.q.message}}","do":[{"id":"n","kind":"post","text":"x"}]}`
)

// first is the code and path of the first problem of a definition.
func first(raw string) (string, string) {
	got := definition.Check([]byte(raw))
	if len(got.Problems) == 0 {
		return "", ""
	}
	return string(got.Problems[0].Code), got.Problems[0].Path
}

// A connector step names its connector and tool itself; data fills only
// its inputs, and its answer's fields are texts.
func TestAConnectorStepNamesItsTool(t *testing.T) {
	step := func(connector, tool string) string {
		return `{"id":"c","kind":"connector","connectorId":"` + connector + `","tool":"` + tool + `","input":{"q":"{{trigger.member}}"}}`
	}
	got := definition.Check([]byte(def(member, step(place, "search"), `{"id":"p","kind":"post","text":"{{steps.c.answer.total}}"}`)))
	want := definition.Tool{Path: "/steps/0", ConnectorID: uuid.MustParse(place), Name: "search"}
	if len(got.Problems) != 0 || !slices.Equal(got.Tools, []definition.Tool{want}) {
		t.Errorf("problems %+v, tools %+v", got.Problems, got.Tools)
	}
	code, path := first(def(member, step(place, "{{trigger.member}}")))
	if code != "plainText" || path != "/steps/0/tool" {
		t.Errorf("a tool data names: %s at %s", code, path)
	}
	_, path = first(def(member, step("{{trigger.member}}", "search")))
	if path != "/steps/0/connectorId" {
		t.Errorf("a connector data names: a problem at %q", path)
	}
}

func TestTheKindsOfActivityHold(t *testing.T) {
	for name, raw := range map[string]string{
		"quiet by its defaults": def(`{"kind":"quiet"}`, `{"id":"p","kind":"post","text":"from {{trigger.first}}"}`),
		"a form with questions": def(`{"kind":"form","text":"Ask","buttons":["Send"],"questions":{"when":"When?"}}`,
			`{"id":"p","kind":"post","text":"{{trigger.values.when}} {{trigger.action}}"}`),
		"a poll of any place":    def(`{"kind":"poll"}`, `{"id":"p","kind":"post","text":"{{trigger.winner}}"}`),
		"a repeat until a press": def(member, asks, again, `{"id":"s","kind":"post","text":"{{steps.r.endedBy}}"}`),
		"a start with its result": def(member, `{"id":"s","kind":"start","workflowId":"`+place+`","waitForEnd":true}`,
			`{"id":"p","kind":"post","text":"{{steps.s.outcome}}"}`),
		"a repeat within a repeat": def(member, `{"id":"o","kind":"repeat","everyMinutes":60,"do":[`+
			`{"id":"i","kind":"repeat","everyMinutes":5,"rounds":2,"do":[`+wait+`]}]}`),
		"a repeat until an entry's": def(`{"kind":"recordChanged","change":"overdue","overdueMinutes":60}`,
			`{"id":"r","kind":"repeat","everyMinutes":60,"untilDone":"{{trigger.entry}}","do":[`+wait+`]}`),
	} {
		if code, path := first(raw); code != "" {
			t.Errorf("%s: %s at %s", name, code, path)
		}
	}
	got := definition.Check([]byte(def(member, `{"id":"s","kind":"start","workflowId":"`+place+`"}`, again)))
	if len(got.Workflows) != 1 || got.Workflows[0].Path != "/steps/0/workflowId" || len(got.Intervals) != 1 || got.Intervals[0].Minutes != 30 {
		t.Errorf("named %+v, intervals %+v", got.Workflows, got.Intervals)
	}
}

func TestTheKindsOfActivityAreChecked(t *testing.T) {
	for name, c := range map[string]struct{ raw, code, path string }{
		"a longest wait below the quiet": {def(`{"kind":"quiet","quietMinutes":60,"maxWaitMinutes":30}`, wait), "maxWait", "/trigger/maxWaitMinutes"},
		"a form without a button":        {def(`{"kind":"form","text":"Ask"}`, wait), "needed", "/trigger/buttons"},
		"a press of no button": {def(member, `{"id":"q","kind":"post","text":"Done?"}`, again), "pressable",
			"/steps/1/untilPressed"},
		"more than 200 rounds": {def(member, `{"id":"r","kind":"repeat","everyMinutes":5,"rounds":201,"do":[`+wait+`]}`), "number", "/steps/0/rounds"},
		"a workflow a value names": {def(`{"kind":"command","command":"x"}`, `{"id":"s","kind":"start","workflowId":"{{trigger.text}}"}`), "",
			"/steps/0/workflowId"},
		"what a round gave, after it": {def(member, asks, again, `{"id":"p","kind":"post","text":"{{steps.n.message}}"}`), "", "/steps/2/text"},
	} {
		code, path := first(c.raw)
		if path != c.path || code == "" || c.code != "" && code != c.code {
			t.Errorf("%s: %q at %q; want %q at %q", name, code, path, c.code, c.path)
		}
	}
}

func TestADocumentStepReadsOnlyItsFields(t *testing.T) {
	const updated = `{"kind":"recordChanged","change":"documentUpdated"}`
	step := func(fields string) string { return def(updated, `{"id":"d","kind":"document",`+fields+`}`) }
	for name, c := range map[string]struct{ def, path string }{
		"creates":                  {step(`"write":"create","title":"Notes","text":"x"`), ""},
		"appends":                  {step(`"write":"append","document":"{{trigger.document}}","text":"x"`), ""},
		"writes a section":         {step(`"write":"section","place":"` + place + `","heading":"Next","text":"x"`), ""},
		"creates without a title":  {step(`"write":"create","text":"x"`), "/steps/0/title"},
		"a section of no heading":  {step(`"write":"section","text":"x"`), "/steps/0/heading"},
		"appends under a heading":  {step(`"write":"append","heading":"Next","text":"x"`), "/steps/0/heading"},
		"creates one that is":      {step(`"write":"create","title":"N","document":"{{trigger.document}}","text":"x"`), "/steps/0/document"},
		"a document and a place":   {step(`"write":"append","place":"` + place + `","document":"{{trigger.document}}","text":"x"`), "/steps/0/place"},
		"a document written there": {step(`"write":"append","document":"` + place + `","text":"x"`), "/steps/0/document"},
	} {
		got := definition.Check([]byte(c.def))
		if c.path == "" && len(got.Problems) == 0 || len(got.Problems) == 1 && got.Problems[0].Path == c.path {
			continue
		}
		t.Errorf("%s: %+v", name, got.Problems)
	}
}

// A step for the person who started the run goes with a trigger a person
// starts, and gives later steps nothing.
func TestATellNeedsAPersonWhoStartsTheRun(t *testing.T) {
	const tell = `{"id":"p","kind":"tell","text":"x"}`
	form := `{"kind":"form","text":"Ask","buttons":["Send"]}`
	command := `{"kind":"command","command":"who"}`
	everywhere := `{"kind":"command","command":"who","everywhere":true}`
	answer := `{"id":"a","kind":"post","answer":true,"text":"x"}`
	call := `{"id":"c","kind":"call","url":"https://example.com/","fields":{"a":"b"},"onFailure":"recover","recover":[` + tell + `]}`
	for name, c := range map[string]struct {
		def  string
		want definition.Code
	}{
		"a command":             {def(command, tell), ""},
		"a form":                {def(form, tell), ""},
		"a schedule":            {def(`{"kind":"schedule","everyMinutes":60}`, tell), definition.CodeStarterTrigger},
		"a message":             {def(`{"kind":"message"}`, tell), definition.CodeStarterTrigger},
		"a command everywhere":  {def(everywhere, tell), definition.CodeAfterAnswer},
		"its answer first":      {def(everywhere, answer+","+tell), ""},
		"a failed call's steps": {def(everywhere, call+","+answer), definition.CodeAfterAnswer},
		"its message":           {def(command, tell+`,{"id":"q","kind":"post","text":"{{steps.p.message}}"}`), definition.CodeUnknownReference},
	} {
		t.Run(name, func(t *testing.T) {
			got := definition.Check([]byte(c.def)).Problems
			if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || got[0].Code != c.want) {
				t.Errorf("problems %+v", got)
			}
		})
	}
}
