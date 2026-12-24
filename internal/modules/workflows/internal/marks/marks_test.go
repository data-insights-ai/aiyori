// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package marks_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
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
