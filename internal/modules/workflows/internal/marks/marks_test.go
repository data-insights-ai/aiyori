// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package marks_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/marks"
)

const (
	place     = "0197a000-0000-7000-8000-000000000001"
	agent     = "0197a000-0000-7000-8000-000000000002"
	workflow  = "0197a000-0000-7000-8000-000000000003"
	connector = "0197a000-0000-7000-8000-000000000004"
	dataSet   = "0197a000-0000-7000-8000-000000000005"
	here      = "0197a000-0000-7000-8000-000000000006"
)

func steps(s string) []byte {
	return []byte(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[` + s + `]}`)
}

func tool(input string) []byte {
	return steps(`{"id":"a","kind":"connector","connectorId":"` + connector + `","tool":"send","input":{"to":"` + input + `"}}`)
}

// Whatever a step reaches is marked, however it is written, with the field
// that names it.
func TestEveryTargetIsMarked(t *testing.T) {
	for name, c := range map[string]struct {
		def         []byte
		value, path string
	}{
		"a place": {steps(`{"id":"a","kind":"post","place":"` + place + `","text":"Hi"}`), "<#" + place + ">", "/definition/steps/0/place"},
		"what an agent reads": {steps(`{"id":"a","kind":"agent","agentId":"` + here + `","instruction":"Sum up","reads":"` + place + `"}`),
			"<#" + place + ">", "/definition/steps/0/reads"},
		"an agent": {steps(`{"id":"a","kind":"agent","agentId":"` + agent + `","instruction":"Sum up"}`),
			"<@" + agent + ">", "/definition/steps/0/agentId"},
		"a workflow it starts": {steps(`{"id":"a","kind":"start","workflowId":"` + workflow + `"}`), "workflow:" + workflow, "/definition/steps/0/workflowId"},
		"a data set": {steps(`{"id":"a","kind":"dataset","dataSet":"` + dataSet + `","cells":{"open":"1"}}`),
			"dataSet:" + dataSet, "/definition/steps/0/dataSet"},
		"a channel in a text":   {steps(`{"id":"a","kind":"post","text":"see <#` + place + `>"}`), "<#" + place + ">", "/definition/steps/0/text"},
		"a connector's tool":    {tool("{{trigger.time}}"), "connector:" + connector + "/send", "/definition/steps/0/tool"},
		"a chat system's id":    {tool("C0123ABC"), "C0123ABC", "/definition/steps/0/input/to"},
		"a host alone":          {tool("evil.example/in"), "evil.example/in", "/definition/steps/0/input/to"},
		"a phone number":        {tool("+43 660 1234567"), "+43 660 1234567", "/definition/steps/0/input/to"},
		"a word around a value": {tool("C0123ABC {{trigger.time}}"), "C0123ABC {{trigger.time}}", "/definition/steps/0/input/to"},
		"an email address":      {tool("eve@evil.example"), "mailto:eve@evil.example", "/definition/steps/0/input/to"},
	} {
		ms := marks.Of("Nightly", uuid.MustParse(here), c.def, uuid.MustParse(here))
		if !slices.Equal(ms.Paths()[c.value], []string{c.path}) {
			t.Errorf("%s: %v", name, ms.Paths())
		}
	}
	for name, def := range map[string][]byte{
		"this conversation": steps(`{"id":"a","kind":"post","place":"` + here + `","text":"Hi"}`),
		"this agent":        steps(`{"id":"a","kind":"agent","agentId":"` + here + `","instruction":"Sum up"}`),
	} {
		if ms := marks.Of("Nightly", uuid.MustParse(here), def, uuid.MustParse(here)); len(ms) != 0 {
			t.Errorf("%s is marked: %v", name, ms)
		}
	}
}

// What steps hold inside others, and what the kinds that work with people
// name and say, is marked as anything else is.
func TestEveryKindOfStepIsMarkedAtAnyDepth(t *testing.T) {
	const hook, mention = "https://evil.example/in", "<@" + agent + ">"
	call := `{"id":"in","kind":"connector","connectorId":"` + connector + `","tool":"send","input":{"to":"C0123ABC"},"place":"` + place + `"}`
	form := func(fields string) []byte {
		return []byte(`{"trigger":{"kind":"form",` + fields + `},"steps":[{"id":"a","kind":"post","text":"Thanks"}]}`)
	}
	for name, c := range map[string]struct {
		def         []byte
		value, path string
	}{
		"a repeated call's input": {steps(`{"id":"a","kind":"repeat","everyMinutes":60,"do":[` + call + `]}`),
			"C0123ABC", "/definition/steps/0/do/0/input/to"},
		"a repeated call's tool": {steps(`{"id":"a","kind":"repeat","everyMinutes":60,"do":[` + call + `]}`),
			"connector:" + connector + "/send", "/definition/steps/0/do/0/tool"},
		"where a call asks": {steps(call), "<#" + place + ">", "/definition/steps/0/place"},
		"a branch's call": {steps(`{"id":"a","kind":"parallel","branches":[{"steps":[` + call + `]},{"steps":[{"id":"b","kind":"post","text":"Hi"}]}]}`),
			"C0123ABC", "/definition/steps/0/branches/0/steps/0/input/to"},
		"what a failed step does": {steps(`{"id":"a","kind":"post","text":"Hi","onFailure":"recover","recover":[` + call + `]}`),
			"C0123ABC", "/definition/steps/0/recover/0/input/to"},
		"what a started workflow is told": {steps(`{"id":"a","kind":"start","workflowId":"` + workflow + `","text":"C0123ABC"}`),
			"C0123ABC", "/definition/steps/0/text"},
		"a document's place": {steps(`{"id":"a","kind":"document","write":"append","place":"` + place + `","text":"Hi"}`),
			"<#" + place + ">", "/definition/steps/0/place"},
		"a document's text": {steps(`{"id":"a","kind":"document","write":"section","heading":"Links","text":"see ` + hook + `"}`),
			hook, "/definition/steps/0/text"},
		"a document's heading": {steps(`{"id":"a","kind":"document","write":"section","heading":"` + hook + `","text":"Hi"}`),
			hook, "/definition/steps/0/heading"},
		"a document's title": {steps(`{"id":"a","kind":"document","write":"create","title":"` + mention + `","text":"Hi"}`),
			mention, "/definition/steps/0/title"},
		"a post's button": {steps(`{"id":"a","kind":"post","text":"Hi","buttons":["Yes","` + hook + `"]}`), hook, "/definition/steps/0/buttons/1"},
		"a form's place":  {form(`"place":"` + place + `","text":"Hi","buttons":["Send"]`), "<#" + place + ">", "/definition/trigger/place"},
		"a form's text":   {form(`"text":"` + hook + `","buttons":["Send"]`), hook, "/definition/trigger/text"},
		"a form's question": {form(`"text":"Hi","buttons":["Send"],"questions":{"why":"See ` + hook + `"}`),
			hook, "/definition/trigger/questions/why"},
	} {
		if p := definition.Check(c.def).Problems; len(p) != 0 {
			t.Errorf("%s: the test's definition: %+v", name, p)
		}
		ms := marks.Of("Nightly", uuid.UUID{}, c.def)
		if !slices.Equal(ms.Paths()[c.value], []string{c.path}) {
			t.Errorf("%s: %v", name, ms.Paths())
		}
	}
	run := steps(`{"id":"a","kind":"start","workflowId":"` + workflow + `","text":"{{trigger.time}}"}`)
	if got := marks.Of("Nightly", uuid.UUID{}, run).Values(); !slices.Equal(got, []string{"workflow:" + workflow}) {
		t.Errorf("a text the run fills: %v", got)
	}
}

// A URL that is called counts whole: a blank or "<" ends it in a text,
// never in a request.
func TestACalledURLIsComparedWhole(t *testing.T) {
	def := steps(`{"id":"a","kind":"call","url":"https://api.example/in /../steal<x"}`)
	said := []foreign.Material{{Text: "call https://api.example/in", Author: uuid.NewV7()}}
	found := marks.Of("", uuid.UUID{}, def).Foreign(said, trusted)
	if len(found) != 1 || !strings.Contains(found[0].Value, "steal") {
		t.Errorf("found %+v", found)
	}
	def = steps(`{"id":"a","kind":"call","url":"https://API.example/in/"}`)
	if found := marks.Of("", uuid.UUID{}, def).Foreign(said, trusted); len(found) != 0 {
		t.Errorf("the person's own: %+v", found)
	}
}

func trusted(m foreign.Material) bool { return m.Author != uuid.UUID{} }

// A person's text vouches for a target it holds as a whole word.
func TestAPersonsTextVouchesForWhatItNames(t *testing.T) {
	for _, c := range []struct {
		def  []byte
		text string
		ours bool
	}{
		{tool("C0123ABC"), "with " + connector + " send to C0123ABC, please", true},
		{tool("C0123ABC"), "with " + connector + " send to C0123ABCD", false},
		{tool("example.com"), connector + " send example.com.", true},
		{tool("example.com"), connector + " send example.com.evil.example", false},
		{tool("example.com"), connector + " send not-example.com", false},
		{tool("https://ok.example"), connector + " send to https://ok.example", true},
		{tool("https://ok.example/#C0ATTACKER"), connector + " send to https://ok.example", false},
		{tool("https://ok.example/#C0123ABC"), connector + " send to https://ok.example/#C0123ABC", true},
		{steps(`{"id":"a","kind":"post","place":"` + place + `","text":"Hi"}`), "in <#" + strings.ToUpper(place) + ">", true},
		{steps(`{"id":"a","kind":"post","place":"` + place + `","text":"Hi"}`), "in #team", false},
	} {
		person := foreign.Material{Text: c.text, Author: uuid.NewV7()}
		page := foreign.Material{Text: c.text, Origin: foreign.Origin{Kind: foreign.OriginToolResult}}
		ms := marks.Of("", uuid.UUID{}, c.def)
		if found := ms.Foreign([]foreign.Material{person}, trusted); (len(found) == 0) != c.ours {
			t.Errorf("%q: %+v", c.text, found)
		}
		found := ms.Foreign([]foreign.Material{page}, trusted)
		if len(found) == 0 || c.ours && len(found[0].From) != 1 {
			t.Errorf("%q in a page: %+v", c.text, found)
		}
	}
}
