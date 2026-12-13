// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"strings"
	"testing"

	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func tool(name string) runs.ToolSpec {
	return runs.ToolSpec{Name: name, Schema: map[string]any{"type": "object"}}
}

// The script reads the thread, follows the first skill and reacts when
// asked with 👍, one call a round, then says what it did in the demo's
// language.
func TestTheScriptedProviderReplaysItsToolCallsThenAnswers(t *testing.T) {
	p, err := rhollm.New(rhollm.Scripted, rhollm.WithScriptedLanguage("de"))
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := p.Catalog().Model(rhollm.Scripted, rhollm.ScriptedModel); !ok || !m.Priced {
		t.Fatalf("catalog without the scripted model: %+v", m)
	}
	call := runs.Call{
		Provider: rhollm.Scripted, Model: rhollm.ScriptedModel, MaxTokens: 100,
		Messages: []runs.Message{{Text: `{"id":"m1","text":"Können Sie das 👍 bestätigen?"}`}},
		Tools:    []runs.ToolSpec{tool("read_thread"), readSkill, tool("react")},
	}
	var names []string
	for range 3 {
		got, text, _ := calls(t, p, call)
		if len(got) != 1 || text != "" {
			t.Fatalf("round %d: calls %+v, text %q", len(names), got, text)
		}
		names = append(names, got[0].Name)
		call.Turns = append(call.Turns, runs.Turn{Calls: got, Results: []runs.ToolResult{{CallID: got[0].ID, Content: "ok"}}})
	}
	if strings.Join(names, ",") != "read_thread,read_skill,react" {
		t.Errorf("calls %v", names)
	}
	got, text, usage := calls(t, p, call)
	if len(got) != 0 || !strings.Contains(text, "geskriptete Assistent") || !strings.Contains(text, "„release-notes“") || !strings.Contains(text, "👍") {
		t.Errorf("calls %+v, answer %q", got, text)
	}
	if usage == nil || usage.CostUSD <= 0 {
		t.Errorf("the script is free, so no limit would hold for it: %+v", usage)
	}
}

func TestTheScriptedProviderIsListedOnlyWhenConfigured(t *testing.T) {
	p, err := rhollm.New("anthropic")
	if err != nil {
		t.Fatal(err)
	}
	if p.Catalog().Providers()[rhollm.Scripted] {
		t.Error("the scripted model is listed without AI_PROVIDER=scripted")
	}
	// Without a 👍 and without tools it only answers, in English by default.
	s, _ := rhollm.New(rhollm.Scripted)
	got, text, _ := calls(t, s, runs.Call{
		Provider: rhollm.Scripted, Model: rhollm.ScriptedModel, Messages: []runs.Message{{Text: `{"id":"m1","text":"hi"}`}},
	})
	if len(got) != 0 || !strings.HasPrefix(text, "I am this demo's scripted assistant") {
		t.Errorf("calls %+v, answer %q", got, text)
	}
}
