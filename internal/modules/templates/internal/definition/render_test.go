// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// joined is a definition whose assistant's instructions are pre, the
// parameter a, mid, the parameter b and post.
func joined(t testing.TB, pre, mid, post string) (definition.Definition, []definition.Problem) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id": "joined", "version": 1,
		"texts": map[string]any{"en": map[string]any{"title": "Joined", "summary": "Joins.", "parameters": map[string]any{"a": "A", "b": "B"}}},
		"parameters": []any{
			map[string]any{"name": "a", "type": "text", "maxLength": 100, "example": "x"},
			map[string]any{"name": "b", "type": "text", "maxLength": 100, "example": "y"},
		},
		"parts": []any{map[string]any{"kind": "agent", "displayName": "Joined", "instructions": pre + "{{params.a}}" + mid + "{{params.b}}" + post}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return definition.Check(raw, catalog())
}

// runReferences are the references of text that are no parameter's: the
// ones a workflow's engine resolves in a run.
func runReferences(text string) []string {
	var out []string
	for _, ref := range workflows.References(text) {
		if !strings.HasPrefix(ref, "params.") {
			out = append(out, ref)
		}
	}
	return out
}

// Values whose braces join the template's text into a reference, or
// into a parameter, are refused (docs/explanation/templates.md, "Rendering").
func TestRenderingRefusesValuesThatMakeAReference(t *testing.T) {
	for name, c := range map[string]struct{ pre, mid, a, b string }{
		"two values side by side":   {pre: "", mid: "", a: "Hi {", b: "{steps.summary.text}}"},
		"braces before a value":     {pre: "{{", mid: " and ", a: "trigger.x}}", b: "y"},
		"a value makes a parameter": {pre: "{", mid: "", a: "{params.b", b: "}}"},
	} {
		d, problems := joined(t, c.pre, c.mid, "")
		if len(problems) > 0 {
			t.Fatalf("%s: the definition: %+v", name, problems)
		}
		parts, problems := definition.Render(d, map[string]any{"a": c.a, "b": c.b}, catalog())
		if parts != nil || len(problems) != 1 || problems[0].Path != "/a" || problems[0].Code != definition.CodeJoinedReference {
			t.Errorf("%s: rendered %+v %+v", name, parts, problems)
		}
	}
}

// A part's place is a channel or channels parameter alone: a run's
// value names no place a template is applied in.
func TestAPartsPlaceIsAParameter(t *testing.T) {
	raw := strings.Replace(standup, `"channelId": "{{params.channel}}"}`, `"channelId": "{{trigger.channelId}}"}`, 1)
	_, problems := check(t, raw)
	if len(problems) != 1 || problems[0].Path != "/parts/1/channelId" || problems[0].Code != definition.CodeParameterType {
		t.Errorf("problems %+v", problems)
	}
}

// Whatever the template's text and the values, a rendered field has
// exactly the run's references its text has.
func FuzzRenderingKeepsTheRunsReferences(f *testing.F) {
	f.Add("", "", "", "Hi {", "{steps.summary.text}}")
	f.Add("{{", " and ", "", "trigger.x}}", "y")
	f.Add("Ask ", " then {{trigger.x}} ", ".", "x", "y")
	f.Add("{", "", "}", "{params.b", "}}")
	f.Fuzz(func(t *testing.T, pre, mid, post, a, b string) {
		if !utf8.ValidString(pre) || !utf8.ValidString(mid) || !utf8.ValidString(post) {
			t.Skip() // no JSON text
		}
		d, problems := joined(t, pre, mid, post)
		if len(problems) > 0 {
			t.Skip()
		}
		parts, problems := definition.Render(d, map[string]any{"a": a, "b": b}, catalog())
		if len(problems) > 0 {
			return
		}
		text := pre + "{{params.a}}" + mid + "{{params.b}}" + post
		got, _ := parts[0].Fields["instructions"].(string)
		if want := runReferences(text); !slices.Equal(workflows.References(got), want) {
			t.Errorf("%q with %q, %q: %q has %q, not %q", text, a, b, got, workflows.References(got), want)
		}
	})
}

// A text that names a parameter many times cannot render past the
// definition's own bound: the values put in count, not only the
// references' few bytes.
func TestRenderingRefusesATextThatGrowsPastTheBound(t *testing.T) {
	refs := definition.MaxBytes/4000 + 1
	d, problems := joined(t, strings.Repeat("{{params.a}}", refs), "", "")
	if len(problems) > 0 {
		t.Fatalf("the definition: %+v", problems)
	}
	values := map[string]any{"a": strings.Repeat("x", 100), "b": "y"}

	parts, problems := definition.Render(d, values, catalog())
	if parts == nil || len(problems) > 0 {
		t.Fatalf("a small render: %d parts, %+v", len(parts), problems)
	}

	d, problems = joined(t, strings.Repeat("{{params.a}}", definition.MaxBytes/100+1), "", "")
	if len(problems) > 0 {
		t.Fatalf("the definition: %+v", problems)
	}

	parts, problems = definition.Render(d, values, catalog())
	if parts != nil || len(problems) != 1 || problems[0].Code != workflows.CodeTooLarge {
		t.Fatalf("got %d parts, %+v, want one %s", len(parts), problems, workflows.CodeTooLarge)
	}
}

// The template's assistant goes where the workflow names it, and nowhere
// else: a rendered workflow part names it by its id once applied.
func TestTheAssistantFillsItsPlaceInAWorkflow(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"id": "filled", "version": 1,
		"texts":      map[string]any{"en": map[string]any{"title": "Filled", "summary": "Fills.", "parameters": map[string]any{"channel": "C"}}},
		"parameters": []any{map[string]any{"name": "channel", "type": "channel", "example": "Team"}},
		"parts": []any{
			map[string]any{"kind": "agent", "displayName": "Bot"},
			map[string]any{"kind": "workflow", "scope": "channel", "channelId": "{{params.channel}}", "name": "Ask", "definition": map[string]any{
				"trigger": map[string]any{"kind": "member"},
				"steps":   []any{map[string]any{"id": "a", "kind": "agent", "agentId": map[string]any{"example": "Bot"}, "instruction": "Welcome."}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d, problems := definition.Check(raw, catalog())
	if len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
	const c1 = "0193a1b2-0000-7000-8000-000000000001"
	parts, problems := definition.Render(d, map[string]any{"channel": c1}, catalog())
	if len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
	fields := definition.WithAssistant(parts[1], "a1", catalog())
	steps := fields["definition"].(map[string]any)["steps"].([]any)
	if got := steps[0].(map[string]any)["agentId"]; got != "a1" || fields["channelId"] != c1 || fields["name"] != "Ask" {
		t.Errorf("filled %+v", fields)
	}
	if got := definition.WithAssistant(parts[0], "a1", catalog()); got["displayName"] != "Bot" {
		t.Errorf("the assistant part %+v", got)
	}
}

// The policy narrows how many channels a parameter takes; ten without one.
func TestAChannelsParameterTakesAsManyAsTheTemplatesPolicyAllows(t *testing.T) {
	for limit, want := range map[int]int{0: definition.MaxTargets, 2: 2} {
		d := definition.Definition{
			MaxChannels: limit, Parameters: []definition.Parameter{{Name: "rooms", Type: definition.TypeChannels}},
			Parts: []map[string]any{{"kind": definition.KindMembership, "channelId": "{{params.rooms}}"}},
		}
		var rooms []any
		for range want {
			rooms = append(rooms, uuid.NewV7().String())
		}
		parts, problems := definition.Render(d, map[string]any{"rooms": rooms}, catalog())
		if len(problems) > 0 || len(parts) != want {
			t.Errorf("%d channels: %d parts, %+v", want, len(parts), problems)
		}
		_, problems = definition.Render(d, map[string]any{"rooms": append(rooms, uuid.NewV7().String())}, catalog())
		if len(problems) != 1 || problems[0].Path != "/rooms" {
			t.Errorf("%d channels: %+v", want+1, problems)
		}
	}
}
