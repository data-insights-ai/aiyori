// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

	llm "github.com/bds421/rho-llm"

	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

var readSkill = runs.ToolSpec{
	Name: "read_skill", Description: "Read a skill.",
	Schema: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string", "enum": []any{"release-notes"}}}},
}

// calls streams c and returns the tool calls and text it yields.
func calls(t *testing.T, p *rhollm.Provider, c runs.Call) ([]runs.ToolCall, string, *runs.Usage) {
	t.Helper()
	var out []runs.ToolCall
	var text strings.Builder
	var usage *runs.Usage
	for d, err := range p.Stream(t.Context(), c) {
		if err != nil {
			t.Fatal(err)
		}
		if d.Call != nil {
			out = append(out, *d.Call)
		}
		if d.Usage != nil {
			usage = d.Usage
		}
		text.WriteString(d.Text)
	}
	return out, text.String(), usage
}

// One Stream is one round: the model's calls come out, and the next round
// carries them with their results.
func TestARoundYieldsTheModelsCallsAndTheNextCarriesTheResults(t *testing.T) {
	p, err := rhollm.New(rhollm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	call := plainCall(rhollm.Fake, "fake-small")
	call.Tools = []runs.ToolSpec{readSkill}
	first, text, usage := calls(t, p, call)
	if len(first) != 1 || first[0].Name != "read_skill" || first[0].Input["name"] != "release-notes" || text != "" || usage == nil || usage.InputTokens == 0 {
		t.Fatalf("calls %+v, text %q, usage %+v", first, text, usage)
	}
	call.Turns = []runs.Turn{{Calls: first, Results: []runs.ToolResult{{CallID: first[0].ID, Content: "Answer as a haiku."}}}}
	second, text, _ := calls(t, p, call)
	if len(second) != 0 || text != rhollm.FakeAnswer+" It followed the skill release-notes." {
		t.Errorf("calls %+v, text %q", second, text)
	}
}

// A round after the last tool call keeps the tools and the tool choice,
// which lead the cached prefix, and tells the model in text after the
// newest results that it may not call again.
func TestNoMoreToolsAsksForTextAndKeepsTheTools(t *testing.T) {
	var got llm.Request
	mock := llm.NewMockClient("anthropic", "m")
	mock.SetResponseFunc(func(req llm.Request) (*llm.Response, error) {
		got = req
		return &llm.Response{Content: "Done.", StopReason: llm.StopEndTurn}, nil
	})
	p, _ := withMock(t, mock)
	call := plainCall("anthropic", "m")
	call.Tools, call.NoMoreTools = []runs.ToolSpec{readSkill}, true
	call.Turns = []runs.Turn{{
		Calls:   []runs.ToolCall{{ID: "t", Name: "read_skill", Input: map[string]any{"name": "release-notes"}}},
		Results: []runs.ToolResult{{CallID: "t", Content: "Answer as a haiku."}},
	}}
	if _, text, _ := calls(t, p, call); text != "Done." {
		t.Errorf("text %q", text)
	}
	last := got.Messages[len(got.Messages)-1].Content
	if got.ToolChoice != nil || len(got.Tools) != 1 || len(last) != 2 || last[0].Type != llm.ContentToolResult || last[1].Text != runs.NoMoreToolsNote {
		t.Errorf("tool choice %+v, tools %d, last turn %+v", got.ToolChoice, len(got.Tools), last)
	}
}

func TestAStoppedLaterRoundIsChargedAsEstimated(t *testing.T) {
	mock := llm.NewMockClient("anthropic", "m")
	mock.SetResponseFunc(func(llm.Request) (*llm.Response, error) { return nil, context.Canceled })
	p, _ := withMock(t, mock)
	skill := strings.Repeat("Answer as a haiku. ", 300)
	call := plainCall("anthropic", pricedModel(t))
	call.Tools = []runs.ToolSpec{readSkill}
	call.Turns = []runs.Turn{{
		Calls:   []runs.ToolCall{{ID: "t", Name: "read_skill", Input: map[string]any{"name": "release-notes"}}},
		Results: []runs.ToolResult{{CallID: "t", Content: skill}},
	}}
	_, usage, err := collect(t, p, call)
	if !errors.Is(err, context.Canceled) || usage == nil {
		t.Fatalf("usage %+v, %v", usage, err)
	}
	// The round carries the skill: its estimate alone is more than a third
	// of the skill's characters.
	if usage.InputTokens <= len(skill)/3 || usage.CostUSD <= 0 {
		t.Errorf("usage %+v: the stopped round is charged for its whole request", usage)
	}
	if est := p.Estimate(call, ""); est.InputTokens <= len(skill)/3 {
		t.Errorf("estimate %+v: the whole request", est)
	}
}

// brokenStream streams text with only the input counted, then breaks,
// as Anthropic does when a stream fails after message_start.
type brokenStream struct {
	*llm.MockClient
	text string
}

func (b brokenStream) Stream(context.Context, llm.Request) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		if yield(llm.StreamEvent{Type: llm.EventContent, Text: b.text}, nil) {
			yield(llm.StreamEvent{Type: llm.EventError, InputTokens: 10, OutputTokens: 1}, errors.New("connection reset"))
		}
	}
}

func TestARoundBrokenAfterItsInputCountPaysAtLeastForWhatItStreamed(t *testing.T) {
	text := strings.Repeat("A long answer. ", 100)
	p, err := rhollm.New("anthropic", rhollm.WithClient(func(llm.Config) (llm.Client, error) {
		return brokenStream{llm.NewMockClient("anthropic", "m"), text}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	call := plainCall("anthropic", pricedModel(t))
	call.MaxTokens = 1000
	_, usage, err := collect(t, p, call)
	if err == nil || usage == nil {
		t.Fatalf("usage %+v, %v", usage, err)
	}
	if usage.InputTokens != 10 || usage.OutputTokens <= len(text)/3 {
		t.Errorf("usage %+v: the reported input, and the streamed text at least", usage)
	}
}

// A NUL byte the model writes reaches no column that refuses it: in its
// text and in a call's input it is the replacement character.
func TestANULByteTheModelWroteIsReplaced(t *testing.T) {
	mock := llm.NewMockClient("anthropic", "m").PushStream(
		llm.StreamEvent{Type: llm.EventContent, Text: "a\x00b"},
		llm.StreamEvent{Type: llm.EventToolUse, ToolCall: &llm.ToolCall{ID: "c", Name: "read_skill", Input: map[string]any{"name": "x\x00y"}}},
		llm.StreamEvent{Type: llm.EventDone, InputTokens: 1, OutputTokens: 1},
	)
	p, _ := withMock(t, mock)
	call := plainCall("anthropic", pricedModel(t))
	call.Tools = []runs.ToolSpec{readSkill}
	got, text, _ := calls(t, p, call)
	if text != "a\uFFFDb" || len(got) != 1 || got[0].Input["name"] != "x\uFFFDy" {
		t.Errorf("text %q, calls %+v", text, got)
	}
}
