// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const (
	place     = "0193f0a0-0000-7000-8000-000000000001"
	assistant = "0193f0a0-0000-7000-8000-000000000002"
	person    = "0193f0a0-0000-7000-8000-000000000003"
)

// standup is a daily question in a channel, summed up by an assistant.
const standup = `{
  "trigger": {"kind": "schedule", "times": ["09:00"], "weekdays": ["mon","tue","wed","thu","fri"], "timeZone": "Europe/Vienna"},
  "steps": [
    {"id": "ask", "kind": "post", "place": "` + place + `", "text": "What did you do, what is next, what blocks you?"},
    {"id": "later", "kind": "wait", "minutes": 120},
    {"id": "sum", "kind": "agent", "agentId": "` + assistant + `", "place": "` + place + `",
     "instruction": "Sum up the answers in the thread of {{steps.ask.message}}.", "thread": "run"}
  ]
}`

func TestADefinitionOfTheCatalogHolds(t *testing.T) {
	got := definition.Check([]byte(standup))
	if len(got.Problems) != 0 {
		t.Fatalf("problems: %+v", got.Problems)
	}
	if len(got.Places) != 2 || len(got.Assistants) != 1 || got.Assistants[0].Path != "/steps/2/agentId" {
		t.Errorf("named: %+v", got)
	}
	if len(got.AgentSteps) != 1 || got.AgentSteps[0].ID != "sum" {
		t.Errorf("agent steps: %+v", got.AgentSteps)
	}
}

// def is a definition of a trigger and steps.
func def(trigger string, steps ...string) string {
	return `{"trigger":` + trigger + `,"steps":[` + strings.Join(steps, ",") + `]}`
}

const (
	member = `{"kind":"member"}`
	wait   = `{"id":"a","kind":"wait","minutes":1}`
	branch = `{"id":"c","kind":"condition","comparisons":[{"value":"{{trigger.member}}","op":"empty"}],` +
		`"then":[{"id":"p","kind":"post","text":"x"}]}`
)

func TestEveryProblemIsReportedWithItsPath(t *testing.T) {
	cases := map[string]struct{ def, path string }{
		"an unknown trigger":    {def(`{"kind":"rain"}`, wait), "/trigger/kind"},
		"an unknown field":      {def(`{"kind":"member","color":1}`, wait), "/trigger/color"},
		"times and an interval": {def(`{"kind":"schedule","everyMinutes":5,"times":["09:00"]}`, wait), "/trigger"},
		"an interval below 1":   {def(`{"kind":"schedule","everyMinutes":0}`, wait), "/trigger/everyMinutes"},
		"times without a zone":  {def(`{"kind":"schedule","times":["09:00"]}`, wait), "/trigger/timeZone"},
		"no steps":              {def(member), "/steps"},
		"a step without id":     {def(member, `{"kind":"wait","minutes":1}`), "/steps/0/id"},
		"two steps with one id": {def(member, wait, wait), "/steps/1/id"},
		"a missing field":       {def(member, `{"id":"a","kind":"post"}`), "/steps/0/text"},
		"a later step's value": {
			def(member, `{"id":"a","kind":"post","text":"{{steps.b.message}}"}`, `{"id":"b","kind":"post","text":"x"}`), "/steps/0/text",
		},
		"a value of no trigger": {def(member, `{"id":"a","kind":"post","text":"{{trigger.text}}"}`), "/steps/0/text"},
		"text as a target": {
			def(`{"kind":"message"}`, `{"id":"a","kind":"remind","personId":"{{trigger.text}}","text":"x"}`), "/steps/0/personId",
		},
		"a reference in a target": {
			def(`{"kind":"message"}`, `{"id":"a","kind":"post","place":"#{{trigger.place}}","text":"x"}`), "/steps/0/place",
		},
		"recover without steps":    {def(member, `{"id":"a","kind":"wait","minutes":1,"onFailure":"recover"}`), "/steps/0/recover"},
		"a branch's value outside": {def(member, branch, `{"id":"q","kind":"post","text":"{{steps.p.message}}"}`), "/steps/1/text"},
		"a label with a reference": {
			def(member, `{"id":"a","kind":"ask","people":["`+person+`"],"question":"ok?","actions":["{{trigger.member}}"]}`), "/steps/0/actions/0",
		},
		"a deadline of an entry that does not wait": {
			def(member, `{"id":"e","kind":"record","entryKind":"decision","text":"x","deadlineMinutes":60}`), "/steps/0/deadlineMinutes",
		},
		"overdue without minutes": {def(`{"kind":"recordChanged","change":"overdue"}`, wait), "/trigger/overdueMinutes"},
		"an entry kind of a document": {
			def(`{"kind":"recordChanged","change":"documentUpdated","entryKind":"decision"}`, wait), "/trigger/entryKind",
		},
		"minutes without overdue": {def(`{"kind":"recordChanged","change":"done","overdueMinutes":5}`, wait), "/trigger/overdueMinutes"},
		"an overdue decision": {
			def(`{"kind":"recordChanged","change":"overdue","overdueMinutes":5,"entryKind":"decision"}`, wait), "/trigger/entryKind",
		},
		// A command fires only in the workflow's own channel: it names no place.
		"a command with a place": {def(`{"kind":"command","place":"`+place+`"}`, wait), "/trigger/place"},
		"no JSON object":         {`[1]`, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := definition.Check([]byte(c.def))
			if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return p.Path == c.path }) {
				t.Errorf("problems %+v, want one at %q", got.Problems, c.path)
			}
		})
	}
}

func TestATargetTakesAnIdTheEngineProduced(t *testing.T) {
	def := `{"trigger":{"kind":"message"},"steps":[
	  {"id":"r","kind":"remind","personId":"{{trigger.author}}","text":"Look at {{trigger.message}}"},
	  {"id":"p","kind":"post","place":"{{trigger.place}}","text":"Noted."}]}`
	if got := definition.Check([]byte(def)); len(got.Problems) != 0 {
		t.Errorf("problems: %+v", got.Problems)
	}
}

func TestStepsNestFourLevelsAndAtMostAThousand(t *testing.T) {
	nest := func(levels int) string {
		inner := `[{"id":"leaf","kind":"wait","minutes":1}]`
		for i := range levels - 1 {
			inner = `[{"id":"c` + strings.Repeat("x", i) + `","kind":"condition","comparisons":[{"value":"{{trigger.member}}","op":"empty"}],"then":` + inner + `}]`
		}
		return `{"trigger":{"kind":"member"},"steps":` + inner + `}`
	}
	if got := definition.Check([]byte(nest(4))); len(got.Problems) != 0 {
		t.Errorf("four levels: %+v", got.Problems)
	}
	if got := definition.Check([]byte(nest(5))); len(got.Problems) == 0 {
		t.Error("five levels were taken")
	}
	var steps []string
	for i := range definition.MaxSteps + 1 {
		steps = append(steps, `{"id":"s`+strconv.Itoa(i)+`","kind":"wait","minutes":1}`)
	}
	big := `{"trigger":{"kind":"member"},"steps":[` + strings.Join(steps, ",") + `]}`
	got := definition.Check([]byte(big))
	bounded := slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return strings.Contains(p.Message, "at most 1000 steps") })
	if !bounded || got.Steps != definition.MaxSteps+1 {
		t.Errorf("1001 steps: %+v", got.Problems)
	}
}

// The catalog is JSON Schema an editor and an agent read; each kind's
// required fields are among its properties.
func TestTheCatalogDescribesEveryKind(t *testing.T) {
	triggers, steps := definition.Catalog()
	if len(triggers) != len(definition.Triggers) || len(steps) != len(definition.Steps) {
		t.Fatalf("catalog: %d triggers, %d steps", len(triggers), len(steps))
	}
	for _, k := range append(triggers, steps...) {
		if _, err := json.Marshal(k.Fields); err != nil {
			t.Fatalf("%s: %v", k.Kind, err)
		}
		props, _ := k.Fields["properties"].(map[string]any)
		for _, name := range k.Fields["required"].([]string) {
			if _, ok := props[name]; !ok {
				t.Errorf("%s requires %s, which it does not describe", k.Kind, name)
			}
		}
	}
}

// A poll step asks the channel a choice of 2 to 20 options, each once,
// and reminds before its deadline; later steps read the winner or the
// tie, the counts and who voted.
func TestAPollStepAsksAChoice(t *testing.T) {
	poll := func(extra string) string {
		return def(member, `{"id":"p","kind":"poll","question":"Where do we eat?"`+extra+`}`,
			`{"id":"say","kind":"post","text":"{{steps.p.winner}} {{steps.p.tie}} {{steps.p.counts}} {{steps.p.voters}} {{steps.p.options}} {{steps.p.message}}"}`)
	}
	got := definition.Check([]byte(poll(`,"options":["Pizza","Sushi"],"multiple":true,"votes":"final","remindMinutes":60,"deadlineMinutes":120`)))
	if len(got.Problems) != 0 {
		t.Fatalf("problems: %+v", got.Problems)
	}
	cases := map[string]struct {
		extra, path string
		code        definition.Code
		params      definition.Params
	}{
		"no options":           {``, "/steps/0/options", definition.CodeNeeded, nil},
		"one option":           {`,"options":["Pizza"]`, "/steps/0/options", definition.CodeList, definition.Params{"min": 2, "max": 20}},
		"a comma in an option": {`,"options":["Pizza","Salt, pepper"]`, "/steps/0/options/1", definition.CodeOptionComma, nil},
		"an option twice":      {`,"options":["Pizza"," Pizza"]`, "/steps/0/options/1", definition.CodeSameOption, nil},
		"21 options":           {`,"options":["` + strings.Repeat(`o","`, 20) + `o21"]`, "/steps/0/options", definition.CodeList, nil},
		"a reminder too late": {`,"options":["Pizza","Sushi"],"remindMinutes":120,"deadlineMinutes":120`, "/steps/0/remindMinutes",
			definition.CodeRemindBeforeDeadline, definition.Params{"deadline": 120}},
		"past the 7 days": {`,"options":["Pizza","Sushi"],"remindMinutes":10080`, "/steps/0/remindMinutes",
			definition.CodeRemindBeforeDeadline, definition.Params{"deadline": 10080}},
		"an anonymous ballot":  {`,"options":["Pizza","Sushi"],"ballot":"anonymous"`, "/steps/0/ballot", definition.CodeUnknownField, nil},
		"another votes' value": {`,"options":["Pizza","Sushi"],"votes":"often"`, "/steps/0/votes", definition.CodeOneOf, nil},
	}
	for name, c := range cases {
		got := definition.Check([]byte(poll(c.extra)))
		found := slices.ContainsFunc(got.Problems, func(p definition.Problem) bool {
			return p.Path == c.path && p.Code == c.code && (c.params == nil || fmt.Sprint(p.Params) == fmt.Sprint(c.params))
		})
		if !found {
			t.Errorf("%s: problems %+v; want %s at %s with %v", name, got.Problems, c.code, c.path, c.params)
		}
	}
	if definition.MaxPollOptions != identity.MaxPollOptions {
		t.Errorf("a poll step takes %d options, chat %d", definition.MaxPollOptions, identity.MaxPollOptions)
	}
	_, steps := definition.Catalog()
	i := slices.IndexFunc(steps, func(s definition.Schema) bool { return s.Kind == "poll" })
	if i < 0 {
		t.Fatal("the catalog lists no poll step")
	}
	fields, _ := steps[i].Fields["properties"].(map[string]any)
	if options, _ := fields["options"].(map[string]any); options["minItems"] != 2 {
		t.Errorf("options %v; want at least 2 items", options)
	}
	results, _ := steps[i].Results["properties"].(map[string]any)
	for _, name := range []string{"message", "options", "counts", "voters", "winner", "tie"} {
		if _, ok := results[name]; !ok {
			t.Errorf("the poll step gives no %s: %v", name, results)
		}
	}
}

// A problem names its code and the values its text names, so a client
// says it in its own language; the message says it in English.
func TestAProblemNamesItsCodeAndValues(t *testing.T) {
	got := definition.Check([]byte(`{"trigger": {"kind": "member"}, "steps": [
	  {"id": "hi", "kind": "post", "text": "Hi {{steps.nope.text}}", "thread": "x"},
	  {"id": "hi", "kind": "remind", "text": "later"}]}`))
	want := map[string]definition.Problem{
		"/steps/0/text": {Code: definition.CodeUnknownReference, Params: definition.Params{"ref": "steps.nope.text"},
			Message: "names {{steps.nope.text}}, which the trigger or an earlier step does not give"},
		"/steps/0/thread": {
			Code: definition.CodeOneOf, Params: definition.Params{"values": "none, trigger, beside, run"}, Message: "one of none, trigger, beside, run",
		},
		"/steps/1/id":       {Code: definition.CodeDuplicateID, Params: definition.Params{"id": "hi"}, Message: "hi is the id of another step"},
		"/steps/1/personId": {Code: definition.CodeNeeded, Message: "is needed"},
	}
	if len(got.Problems) != len(want) {
		t.Fatalf("problems %+v", got.Problems)
	}
	for _, p := range got.Problems {
		w := want[p.Path]
		if p.Code != w.Code || p.Message != w.Message || len(p.Params) != len(w.Params) || fmt.Sprint(p.Params) != fmt.Sprint(w.Params) {
			t.Errorf("%s: %+v, want %+v", p.Path, p, w)
		}
	}
}

// Every code has its English text.
func TestEveryCodeHasItsText(t *testing.T) {
	for _, c := range definition.Codes() {
		p := definition.NewProblem("/x", c, nil)
		if p.Message == "" {
			t.Errorf("%s has no text", c)
		}
	}
}

// JSON Schema's properties have no order, so each field says its place
// (x-order): an editor shows a post's place before its text, and the
// shared failure fields last, as the catalog lists them.
func TestTheCatalogKeepsTheOrderOfTheFields(t *testing.T) {
	_, steps := definition.Catalog()
	i := slices.IndexFunc(steps, func(s definition.Schema) bool { return s.Kind == "post" })
	if i < 0 {
		t.Fatal("no post step")
	}
	props, _ := steps[i].Fields["properties"].(map[string]any)
	order := func(name string) int {
		f, _ := props[name].(map[string]any)
		n, ok := f["x-order"].(int)
		if !ok {
			t.Fatalf("%s has no x-order: %v", name, f)
		}
		return n
	}
	got := []int{order("id"), order("place"), order("text"), order("thread"), order("onFailure"), order("recover")}
	if !slices.IsSorted(got) || len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("post's fields in the order %v", got)
	}
}

// A result that is a choice lists its values, so a condition on it can be
// written: a record step's decision is accepted or rejected, and absent
// when it timed out.
func TestAChoiceResultListsItsValues(t *testing.T) {
	_, steps := definition.Catalog()
	i := slices.IndexFunc(steps, func(s definition.Schema) bool { return s.Kind == "record" })
	if i < 0 {
		t.Fatal("no record step")
	}
	props, _ := steps[i].Results["properties"].(map[string]any)
	decision, _ := props["decision"].(map[string]any)
	values, _ := decision["enum"].([]string)
	if !slices.Equal(values, []string{"accepted", "rejected"}) {
		t.Errorf("decision %v; want its values accepted and rejected", decision)
	}
}

// A shipped template marks where its applier puts an id: the example is
// checked for its form only and listed with its type; a malformed one is
// a problem.
func TestAnExampleValueStandsWhereAnIdGoes(t *testing.T) {
	got := definition.Check([]byte(`{"trigger":{"kind":"message","place":{"example":"Support channel"}},"steps":[
	  {"id":"a","kind":"remind","personId":{"example":"Team lead"},"text":"Look"},
	  {"id":"b","kind":"agent","agentId":{"example":"Helper"},"instruction":"Sum up"}]}`))
	if len(got.Problems) != 0 || len(got.Examples) != 3 || len(got.Places) != 0 {
		t.Fatalf("checked %+v", got)
	}
	want := []definition.Example{
		{Path: "/trigger/place", Type: definition.FieldPlace, Label: "Support channel"},
		{Path: "/steps/0/personId", Type: definition.FieldPerson, Label: "Team lead"},
		{Path: "/steps/1/agentId", Type: definition.FieldAgent, Label: "Helper"},
	}
	if !slices.Equal(got.Examples, want) {
		t.Errorf("examples %+v", got.Examples)
	}
	for _, bad := range []string{`{"example":""}`, `{"example":"x","id":"y"}`, `{"example":"{{trigger.author}}"}`, `{"label":"x"}`} {
		got := definition.Check([]byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"remind","personId":` + bad + `,"text":"x"}]}`))
		if !slices.ContainsFunc(got.Problems, func(p definition.Problem) bool { return p.Path == "/steps/0/personId" }) {
			t.Errorf("%s: problems %+v", bad, got.Problems)
		}
	}
}

// A command trigger registers its command; another trigger, one without
// a command, a name that is no command and a definition that does not
// parse register none.
func TestACommandTriggerRegistersItsCommand(t *testing.T) {
	for def, want := range map[string]string{
		`{"trigger":{"kind":"command","command":"standup"},"steps":[]}`:  "standup",
		`{"trigger":{"kind":"command","label":"Go"},"steps":[]}`:         "",
		`{"trigger":{"kind":"command","command":"Stand Up"},"steps":[]}`: "",
		`{"trigger":{"kind":"member","command":"standup"},"steps":[]}`:   "",
		`{"trigger":`: "",
	} {
		got := definition.CommandOf([]byte(def))
		if got != want {
			t.Errorf("%s: %q, want %q", def, got, want)
		}
	}
}

// An overdue action item reminds its owner of its text, at its message:
// what an event rule of kind actionItem did, as a workflow.
func TestAnOverdueEntryRemindsItsOwner(t *testing.T) {
	def := `{"trigger":{"kind":"recordChanged","change":"overdue","entryKind":"actionItem","overdueMinutes":60},"steps":[
	  {"id":"r","kind":"remind","personId":"{{trigger.owner}}","text":"{{trigger.text}} (due {{trigger.due}})"}]}`
	got := definition.Check([]byte(def))
	if len(got.Problems) != 0 {
		t.Errorf("problems: %+v", got.Problems)
	}
}
