// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Fake is the provider name (AI_PROVIDER=fake) of a model that calls no
// network: it streams FakeAnswer word by word, or fails when the
// conversation holds FakeFailure. Unit, integration and end-to-end tests
// and demos use it.
const Fake = "fake"

// FakeAnswer is what the fake model answers.
const FakeAnswer = "This is the fake model answering. It read the conversation as data and wrote this reply in the thread."

// FakeSkillAnswer closes the fake's answer when it read a skill: with
// skills offered it first reads the first one, so a test sees which
// skills a run had.
const FakeSkillAnswer = " It followed the skill %s."

// fakeTool is the tool the fake calls: the one that reads a skill.
const fakeTool = "read_skill"

// FakeFailure in a message makes the fake model fail as an overloaded
// provider does.
const FakeFailure = "[fake:fail]"

// FakeCallReact in a mention makes the fake model call the tool react on
// the message it answers, once, before it answers (hooks and confirmations
// in tests and demos).
const FakeCallReact = "[fake:call-react]"

// FakeMention in a message makes the fake model end its answer with a
// mention of the last person that message mentions, by the ref it reads
// (an answer's mentions in tests and demos).
const FakeMention = "[fake:mention]"

// fakeRef is a mention by ref as the model reads it.
var fakeRef = regexp.MustCompile(`<@p-[0-9a-f]{10}>`)

// fakeModels: fake-small answers, fake-tiny, the cheaper, decides in observe
// mode (fakeDecision).
var fakeModels = []assistant.Model{
	{Provider: Fake, ID: "fake-small", Label: "Fake model (tests)", Priced: true, PricePer1M: 40},
	{Provider: Fake, ID: FakeDecider, Label: "Fake decider (tests)", Priced: true, PricePer1M: 4},
}

// FakeDecider is the fake model that decides in observe mode: it answers
// every call with a decision (fakeDecision), never with text for a reply.
const FakeDecider = "fake-tiny"

// The fake model's price in US dollars per token, so limits hold for it
// as for a priced model.
const (
	fakeInputPrice  = 10.0 / 1e6
	fakeOutputPrice = 30.0 / 1e6
)

// fakeClient is an llm.Client, so the fake goes the same way through
// Stream as a real provider.
type fakeClient struct{ delay time.Duration }

func (fakeClient) Provider() string { return Fake }
func (fakeClient) Model() string    { return fakeModels[0].ID }
func (fakeClient) Close() error     { return nil }

func (f fakeClient) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	var text strings.Builder
	for ev, err := range f.Stream(ctx, req) {
		if err != nil {
			return nil, err
		}
		text.WriteString(ev.Text)
	}
	return &llm.Response{Model: req.Model, Content: text.String(), StopReason: llm.StopEndTurn}, nil
}

func (f fakeClient) Stream(ctx context.Context, req llm.Request) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		input, fail := fakeInput(req)
		if fail {
			yield(llm.StreamEvent{}, llm.NewOverloadedError(Fake, "the fake model fails on request"))
			return
		}
		skill, read := fakeSkill(req)
		call := fakeCall(req)
		if call == nil && skill != "" && !read {
			call = &llm.ToolCall{ID: "fake-read", Name: fakeTool, Input: map[string]any{"name": skill}}
		}
		if call != nil {
			if yield(llm.StreamEvent{Type: llm.EventToolUse, ToolCall: call}, nil) {
				yield(llm.StreamEvent{Type: llm.EventDone, Model: req.Model, StopReason: llm.StopToolUse, InputTokens: input / 4, OutputTokens: 1}, nil)
			}
			return
		}
		answer := fakeAnswer(req, skill)
		words := strings.SplitAfter(answer, " ")
		for _, w := range words {
			if err := f.wait(ctx); err != nil {
				yield(llm.StreamEvent{}, err)
				return
			}
			if !yield(llm.StreamEvent{Type: llm.EventContent, Text: w}, nil) {
				return
			}
		}
		yield(llm.StreamEvent{Type: llm.EventDone, Model: req.Model, StopReason: llm.StopEndTurn, InputTokens: input / 4, OutputTokens: len(words)}, nil)
	}
}

// fakeAnswer is the decider's decision, or FakeAnswer, closed with the
// skill it read.
func fakeAnswer(req llm.Request, skill string) string {
	if req.Model == FakeDecider {
		return fakeDecision(req)
	}
	if skill != "" {
		return FakeAnswer + fmt.Sprintf(FakeSkillAnswer, skill)
	}
	return FakeAnswer + fakeMention(req)
}

// fakeMention is " " and the last ref a message with FakeMention
// mentions, or nothing.
func fakeMention(req llm.Request) string {
	for _, m := range slices.Backward(req.Messages) {
		for _, part := range m.Content {
			if refs := fakeRef.FindAllString(part.Text, -1); strings.Contains(part.Text, FakeMention) && len(refs) > 0 {
				return " " + refs[len(refs)-1]
			}
		}
	}
	return ""
}

// fakeInput counts the request's characters and tells whether it asks
// the fake to fail.
func fakeInput(req llm.Request) (int, bool) {
	input := len(req.System)
	for _, m := range req.Messages {
		for _, part := range m.Content {
			input += utf8.RuneCountInString(part.Text)
			if strings.Contains(part.Text, FakeFailure) {
				return input, true
			}
		}
	}
	return input, false
}

func (f fakeClient) wait(ctx context.Context) error {
	if f.delay <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("fake model: %w", ctx.Err())
	case <-time.After(f.delay):
		return nil
	}
}

// fakeSkill is the first skill the request offers to read, and whether
// the conversation holds the tool's answer already.
func fakeSkill(req llm.Request) (string, bool) {
	var skill string
	for _, t := range req.Tools {
		props, _ := t.InputSchema["properties"].(map[string]any)
		name, _ := props["name"].(map[string]any)
		if names, _ := name["enum"].([]any); t.Name == fakeTool && len(names) > 0 {
			skill, _ = names[0].(string)
		}
	}
	for _, m := range req.Messages {
		for _, part := range m.Content {
			if part.Type == llm.ContentToolResult {
				return skill, true
			}
		}
	}
	return skill, false
}

// fakeCall is the react call of a first round whose newest message holds
// FakeCallReact and that offers react; nil otherwise.
func fakeCall(req llm.Request) *llm.ToolCall {
	_, read := fakeSkill(req)
	if read || !slices.ContainsFunc(req.Tools, func(t llm.Tool) bool { return t.Name == "react" }) {
		return nil
	}
	newest, ok := fakeNewest(req)
	if !ok || !strings.Contains(newest.Text, FakeCallReact) {
		return nil
	}
	return &llm.ToolCall{ID: "fake-react", Name: "react", Input: map[string]any{"message": newest.ID, "emoji": "👍"}}
}

// fakeMessage is a message of the conversation as a part holds it.
type fakeMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// fakeNewest is the newest message of the conversation: the last part of
// the last user turn that is one, before any tool results.
func fakeNewest(req llm.Request) (fakeMessage, bool) {
	for _, v := range slices.Backward(req.Messages) {
		parts := v.Content
		for _, part := range slices.Backward(parts) {
			var m fakeMessage
			if v.Role == llm.RoleUser && json.Unmarshal([]byte(part.Text), &m) == nil && m.ID != "" {
				return m, true
			}
		}
	}
	return fakeMessage{}, false
}

// FakeReact in the message the fake decider decides on makes it react.
const FakeReact = "[fake:react]"

// fakeDecision is what the fake decider chooses for the newest message:
// a reaction when it holds FakeReact, a reply when it asks a question,
// else nothing.
func fakeDecision(req llm.Request) string {
	newest, ok := fakeNewest(req)
	switch {
	case !ok:
		return `{"act":"none"}`
	case strings.Contains(newest.Text, FakeReact):
		return `{"act":"react","emoji":"👍"}`
	case strings.Contains(newest.Text, "?"):
		return `{"act":"reply"}`
	}
	return `{"act":"none"}`
}
