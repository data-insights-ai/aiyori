// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm_test

import (
	"context"
	"fmt"
	"iter"
	"math"
	"reflect"
	"slices"
	"testing"

	llm "github.com/bds421/rho-llm"

	rhollm "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The conversation goes as alternating turns, each part a block of its
// own; the system prompt and the marked parts are cache breakpoints with
// the call's lifetime, and the provider's cache reads and writes come
// back in the usage, priced.
func TestTheConversationGoesAsCachedTurns(t *testing.T) {
	var got llm.Request
	mock := llm.NewMockClient("anthropic", "m")
	mock.SetResponseFunc(func(req llm.Request) (*llm.Response, error) {
		got = req
		return &llm.Response{Content: "Fine.", StopReason: llm.StopEndTurn, InputTokens: 5, OutputTokens: 2, CacheReadTokens: 900, CacheCreationTokens: 40}, nil
	})
	p, _ := withMock(t, mock)
	call := runs.Call{
		Provider: "anthropic", Model: pricedModel(t), System: "rules", MaxTokens: 100, Cache: runs.CacheHour,
		Messages: []runs.Message{
			{Text: `{"summary":"s"}`, Cache: true}, {Text: `{"text":"hi"}`}, {Own: true, Text: "Hello.", Cache: true}, {Text: `{"text":"and?"}`, Cache: true},
		},
	}
	_, usage, err := collect(t, p, call)
	if err != nil {
		t.Fatal(err)
	}
	roles := make([]llm.Role, len(got.Messages))
	for i, m := range got.Messages {
		roles[i] = m.Role
	}
	if len(roles) != 3 || roles[0] != llm.RoleUser || roles[1] != llm.RoleAssistant || roles[2] != llm.RoleUser || len(got.Messages[0].Content) != 2 {
		t.Fatalf("turns %+v", got.Messages)
	}
	first := got.Messages[0].Content
	if !first[0].CacheControl || first[1].CacheControl || !got.Messages[1].Content[0].CacheControl || !got.Messages[2].Content[0].CacheControl ||
		first[0].CacheTTL != llm.CacheTTL1h || !got.SystemCacheControl || got.SystemCacheTTL != llm.CacheTTL1h {
		t.Errorf("breakpoints %+v, system %v %q", got.Messages, got.SystemCacheControl, got.SystemCacheTTL)
	}
	if usage == nil || usage.CacheReadTokens != 900 || usage.CacheWriteTokens != 40 || usage.CostUSD <= 0 {
		t.Errorf("usage %+v", usage)
	}
	call.Cache = ""
	if _, _, err := collect(t, p, call); err != nil || got.SystemCacheControl || got.Messages[0].Content[0].CacheControl {
		t.Errorf("a call without cache marked %+v (%v)", got, err)
	}
}

// breakpoints are the request's cache breakpoints: "system" and, per
// message and block, "i.j".
func breakpoints(req llm.Request) []string {
	var out []string
	if req.SystemCacheControl {
		out = append(out, "system")
	}
	for i, m := range req.Messages {
		for j, b := range m.Content {
			if b.CacheControl {
				out = append(out, fmt.Sprintf("%d.%d", i, j))
			}
		}
	}
	return out
}

// unmarked is req's messages without their breakpoints, which move from
// round to round and are no part of the cached bytes.
func unmarked(req llm.Request) []llm.Message {
	out := make([]llm.Message, len(req.Messages))
	for i, m := range req.Messages {
		m.Content = slices.Clone(m.Content)
		for j := range m.Content {
			m.Content[j].CacheControl, m.Content[j].CacheTTL = false, ""
		}
		out[i] = m
	}
	return out
}

// Each round of tool use puts a breakpoint on the newest round's last
// result, for five minutes, so the next round reads it from the cache;
// the previous answer's breakpoint yields to it, and a request never has
// more than four. Every round sends the one before unchanged as its prefix, with
// the same tools and system prompt.
func TestEachToolRoundIsACacheBreakpointOnAStablePrefix(t *testing.T) {
	var got []llm.Request
	mock := llm.NewMockClient("anthropic", "m")
	mock.SetResponseFunc(func(req llm.Request) (*llm.Response, error) {
		got = append(got, req)
		return &llm.Response{Content: "Fine.", StopReason: llm.StopEndTurn}, nil
	})
	p, _ := withMock(t, mock)
	call := runs.Call{
		Provider: "anthropic", Model: pricedModel(t), System: "rules", MaxTokens: 100, Cache: runs.CacheHour, Tools: []runs.ToolSpec{readSkill},
		Messages: []runs.Message{
			{Text: `{"summary":"s"}`, Cache: true}, {Text: `{"text":"hi"}`}, {Own: true, Text: "Hello.", Cache: true},
			{Text: `{"text":"and?"}`, Cache: true}, {Text: `{"now":"2026-11-28T10:00:00Z"}`},
		},
	}
	round := func(id string) runs.Turn {
		return runs.Turn{
			Calls:   []runs.ToolCall{{ID: id, Name: "read_skill", Input: map[string]any{"name": "release-notes"}}},
			Results: []runs.ToolResult{{CallID: id, Content: "Answer as a haiku."}},
		}
	}
	for i := range 3 {
		if _, _, err := collect(t, p, call); err != nil {
			t.Fatal(err)
		}
		call.Turns = append(call.Turns, round(fmt.Sprint("t", i)))
	}
	// Messages: 0 the user parts (summary, hi), 1 the answer, 2 the newest
	// and the time, then a model turn and a result turn per round.
	want := [][]string{
		{"system", "0.0", "1.0", "2.0"},
		{"system", "0.0", "2.0", "4.0"},
		{"system", "0.0", "2.0", "6.0"},
	}
	for i, req := range got {
		if b := breakpoints(req); !slices.Equal(b, want[i]) {
			t.Errorf("round %d: breakpoints %v, want %v", i+1, b, want[i])
		}
		// The conversation's breakpoints keep its hour; the round's, the
		// last, takes five minutes (no lifetime named).
		if req.SystemCacheTTL != llm.CacheTTL1h || req.Messages[0].Content[0].CacheTTL != llm.CacheTTL1h {
			t.Errorf("round %d: the conversation's breakpoints lost their hour", i+1)
		}
		if last := req.Messages[len(req.Messages)-1].Content; i > 0 && last[len(last)-1].CacheTTL != "" {
			t.Errorf("round %d: the round's breakpoint has %q, want five minutes", i+1, last[len(last)-1].CacheTTL)
		}
	}
	for i := 1; i < len(got); i++ {
		prev, next := unmarked(got[i-1]), unmarked(got[i])
		if !reflect.DeepEqual(prev, next[:len(prev)]) || !reflect.DeepEqual(got[i-1].Tools, got[i].Tools) ||
			got[i-1].System != got[i].System || got[i].ToolChoice != nil {
			t.Errorf("round %d does not send round %d unchanged as its prefix", i+1, i)
		}
	}
}

// doneStream ends a stream with the usage Anthropic reports, the 1-hour
// share of the cache writes included (rho-llm's mock leaves it out).
type doneStream struct {
	*llm.MockClient
	done llm.StreamEvent
}

func (d doneStream) Stream(context.Context, llm.Request) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		if yield(llm.StreamEvent{Type: llm.EventContent, Text: "Fine."}, nil) {
			yield(d.done, nil)
		}
	}
}

// A round's cache reads and writes are recorded apart and priced by the
// model's rates: reads below the input price, five-minute writes at 1.25
// times and one-hour writes at twice the input price.
func TestCacheReadsAndWritesArePricedByTheirRates(t *testing.T) {
	const model = "claude-opus-5-5" // $4 input, $20 output per million tokens
	done := llm.StreamEvent{
		Type: llm.EventDone, StopReason: llm.StopEndTurn, InputTokens: 1_000_000, OutputTokens: 1_000_000,
		CacheReadTokens: 1_000_000, CacheCreationTokens: 3_000_000, CacheCreation1hTokens: 1_000_000,
	}
	p, err := rhollm.New("anthropic", rhollm.WithClient(func(llm.Config) (llm.Client, error) {
		return doneStream{llm.NewMockClient("anthropic", model), done}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	call := plainCall("anthropic", model)
	call.Cache = runs.CacheHour
	_, usage, err := collect(t, p, call)
	if err != nil || usage == nil {
		t.Fatalf("usage %+v, %v", usage, err)
	}
	// 4 input + 20 output + 0.20 read (0.05x) + 2 x 5 (1.25x, 5 min) + 8 (2x, 1 h).
	if usage.CacheReadTokens != 1_000_000 || usage.CacheWriteTokens != 3_000_000 || math.Abs(usage.CostUSD-42.20) > 1e-9 {
		t.Errorf("usage %+v, want cost 42.20", usage)
	}
}
