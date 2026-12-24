// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"reflect"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// project has a channel part after the parts that name its channel.
const project = `{
 "id": "project", "version": 1,
 "texts": {"en": {"title": "Project", "summary": "Opens a channel.",
   "parameters": {"name": "Name", "kind": "Kind", "team": "Team", "lead": "Lead", "guests": "Guests"}}},
 "parameters": [
  {"name": "name", "type": "text", "maxLength": 80, "example": "acme"},
  {"name": "kind", "type": "choice", "values": ["public", "private"], "example": "private"},
  {"name": "team", "type": "people", "example": ["Bob"]},
  {"name": "lead", "type": "person", "example": "Ada"},
  {"name": "guests", "type": "addresses", "example": ["guest@example.com"]}],
 "parts": [
  {"kind": "agent", "displayName": "{{params.name}}"},
  {"kind": "membership", "channelId": "{{params.room}}"},
  {"kind": "channel", "as": "room", "channelKind": "{{params.kind}}", "name": "{{params.name}}", "topic": "About {{params.name}}",
   "labels": ["customer"], "members": "{{params.team}}", "guests": "{{params.guests}}"},
  {"kind": "channel", "channelKind": "public", "name": "{{params.name}}-leads", "members": ["{{params.lead}}"]}]}`

func projectValues() map[string]any {
	return map[string]any{
		"name": "acme", "kind": "private", "team": []any{uuid.NewV7().String()}, "lead": uuid.NewV7().String(), "guests": []any{"eve@client.example"},
	}
}

// A part names a new channel by its `as` wherever the channel part is:
// an example of its name until it exists, then its id.
func TestPartsNameANewChannelAsTheirPlace(t *testing.T) {
	d, problems := check(t, project)
	if len(problems) != 0 {
		t.Fatalf("checked %+v", problems)
	}
	values := projectValues()
	parts, problems := definition.Render(d, values, catalog())
	if len(problems) != 0 || len(parts) != 4 {
		t.Fatalf("rendered %+v %+v", parts, problems)
	}
	if got := parts[1].Fields["channelId"]; !reflect.DeepEqual(got, map[string]any{"example": "acme"}) {
		t.Errorf("before it exists: %v", got)
	}
	c := parts[2].Fields
	if c["channelKind"] != "private" || c["name"] != "acme" || c["topic"] != "About acme" || !reflect.DeepEqual(c["members"], values["team"]) ||
		!reflect.DeepEqual(c["guests"], values["guests"]) || !reflect.DeepEqual(parts[3].Fields["members"], []any{values["lead"]}) {
		t.Errorf("channel %+v, %+v", c, parts[3].Fields)
	}
	id := uuid.NewV7()
	parts, problems = definition.RenderIn(d, values, definition.Known{Created: map[string]uuid.UUID{"room": id}}, catalog())
	if len(problems) != 0 || parts[1].Fields["channelId"] != id.String() {
		t.Errorf("once it exists: %+v %+v", parts, problems)
	}
	if at, ok := definition.PlaceOf(d, 1); !ok || at != 2 {
		t.Errorf("place %d %v", at, ok)
	}
	if _, ok := definition.PlaceOf(d, 0); ok {
		t.Error("the assistant has a place")
	}
	values["room"] = id.String()
	_, problems = definition.Render(d, values, catalog())
	if len(problems) != 1 || problems[0].Code != definition.CodeUnknownParameter {
		t.Errorf("a value for the new channel: %+v", problems)
	}
}

// Each change of project is one problem at its field.
func TestTheCheckNamesEachProblemOfAChannelPart(t *testing.T) {
	for name, c := range map[string]struct {
		from, to string
		path     string
		code     workflows.Code
	}{
		"as a parameter's name":  {`"as": "room"`, `"as": "name"`, "/parts/2/as", definition.CodeDuplicateName},
		"as no name":             {`"as": "room", `, `"as": "The room", `, "/parts/2/as", definition.CodeParameterName},
		"another kind":           {`"channelKind": "public"`, `"channelKind": "direct"`, "/parts/3/channelKind", workflows.CodeOneOf},
		"no name":                {`"name": "{{params.name}}-leads", `, ``, "/parts/3/name", workflows.CodeNeeded},
		"an address in the text": {`"members": ["{{params.lead}}"]`, `"guests": "eve@client.example"`, "/parts/3/guests", definition.CodeParameterType},
		"a person by id": {
			`["{{params.lead}}"]`, `["{{params.lead}}", "0190a1b2-0000-7000-8000-000000000000"]`,
			"/parts/3/members/1", definition.CodeParameterType,
		},
	} {
		raw := strings.Replace(project, c.from, c.to, 1)
		if raw == project {
			t.Fatalf("%s: nothing replaced", name)
		}
		_, problems := check(t, raw)
		found := false
		for _, p := range problems {
			found = found || p.Path == c.path && p.Code == c.code
		}
		if !found {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}

// Chat refuses a rendered name or topic no channel may have.
func TestAChannelPartsNameIsChecked(t *testing.T) {
	d, _ := check(t, project)
	values := projectValues()
	values["name"] = "Two words"
	parts, problems := definition.Render(d, values, catalog())
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	flows := workflows.NewService(workflows.Ports{})
	problems, err := definition.CheckParts(t.Context(), parts, definition.Owners{Workflows: flows})
	if err != nil || len(problems) != 2 || problems[0].Path != "/parts/2/name" || problems[0].Code != definition.CodeRefused {
		t.Errorf("problems %+v, %v", problems, err)
	}
}
