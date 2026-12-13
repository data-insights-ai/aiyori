// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Scripted is the provider name (AI_PROVIDER=scripted) of a demo
// instance's model without a key: it calls no network and replays a
// fixed script, the same way on every mention. It reads the thread it
// was asked in (read_thread), then the first skill it is offered
// (read_skill), then, when the message holds 👍, reacts with it (react),
// which the demo seed's rule hook asks the person to confirm; and then
// it answers with what it did. The api accepts it only in demo mode.
const Scripted = "scripted"

// ScriptedModel is the scripted provider's one model.
const ScriptedModel = "scripted-assistant"

// scriptedModels: priced like the fake, so the limits hold for it as for
// a real model.
var scriptedModels = []assistant.Model{
	{Provider: Scripted, ID: ScriptedModel, Label: "Scripted demo model (no AI)", Priced: true, PricePer1M: 40},
}

// scriptedReact is what a message holds for the scripted model to react.
const scriptedReact = "👍"

// scriptedClient is an llm.Client, so the script goes the same way through
// Stream as a real provider, tools, hooks and confirmations included.
type scriptedClient struct {
	delay    time.Duration
	language string
}

func (scriptedClient) Provider() string { return Scripted }
func (scriptedClient) Model() string    { return ScriptedModel }
func (scriptedClient) Close() error     { return nil }

func (c scriptedClient) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	var text strings.Builder
	for ev, err := range c.Stream(ctx, req) {
		if err != nil {
			return nil, err
		}
		text.WriteString(ev.Text)
	}
	return &llm.Response{Model: req.Model, Content: text.String(), StopReason: llm.StopEndTurn}, nil
}

func (c scriptedClient) Stream(ctx context.Context, req llm.Request) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		input, _ := fakeInput(req)
		called := scriptedCalled(req)
		if call := scriptedNext(req, called); call != nil {
			if yield(llm.StreamEvent{Type: llm.EventToolUse, ToolCall: call}, nil) {
				yield(llm.StreamEvent{Type: llm.EventDone, Model: req.Model, StopReason: llm.StopToolUse, InputTokens: input / 4, OutputTokens: 1}, nil)
			}
			return
		}
		words := strings.SplitAfter(scriptedAnswer(c.language, called), " ")
		wait := fakeClient{delay: c.delay}
		for _, w := range words {
			if err := wait.wait(ctx); err != nil {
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

// scriptedCalled are the tools the run called so far, by name, with the
// skill read_skill read.
func scriptedCalled(req llm.Request) map[string]string {
	out := map[string]string{}
	for _, m := range req.Messages {
		for _, part := range m.Content {
			if part.Type != llm.ContentToolUse {
				continue
			}
			arg := ""
			if in, ok := part.ToolInput.(map[string]any); ok {
				arg, _ = in["name"].(string)
			}
			out[part.ToolName] = arg
		}
	}
	return out
}

// scriptedNext is the script's next tool call, nil once it is done.
func scriptedNext(req llm.Request, called map[string]string) *llm.ToolCall {
	offers := func(name string) bool {
		_, done := called[name]
		return !done && slices.ContainsFunc(req.Tools, func(t llm.Tool) bool { return t.Name == name })
	}
	newest, ok := fakeNewest(req)
	skill, _ := fakeSkill(req)
	switch {
	case ok && offers("read_thread"):
		return &llm.ToolCall{ID: "scripted-read-thread", Name: "read_thread", Input: map[string]any{"message": newest.ID, "limit": 20}}
	case skill != "" && offers(fakeTool):
		return &llm.ToolCall{ID: "scripted-read-skill", Name: fakeTool, Input: map[string]any{"name": skill}}
	case ok && strings.Contains(newest.Text, scriptedReact) && offers("react"):
		return &llm.ToolCall{ID: "scripted-react", Name: "react", Input: map[string]any{"message": newest.ID, "emoji": scriptedReact}}
	}
	return nil
}

// scriptedTexts are the script's sentences per language (German and
// Spanish formal): the opening, one per tool it called, the close.
var scriptedTexts = map[string]map[string]string{
	"en": {
		"intro":       "I am this demo's scripted assistant: I call no AI model and answer the same way every time.",
		"read_thread": "I read this thread first (read_thread).",
		fakeTool:      "I followed the skill “%s” (read_skill).",
		"react":       "I asked to react with 👍 (react); a rule lets you confirm that first.",
		"outro":       "On an instance with an AI key, the operator's model answers here instead.",
	},
	"de": {
		"intro":       "Ich bin der geskriptete Assistent dieser Demo: Ich rufe kein KI-Modell auf und antworte jedes Mal gleich.",
		"read_thread": "Zuerst habe ich diesen Thread gelesen (read_thread).",
		fakeTool:      "Ich bin dem Skill „%s“ gefolgt (read_skill).",
		"react":       "Ich wollte mit 👍 reagieren (react); eine Regel lässt Sie das zuerst bestätigen.",
		"outro":       "Auf einer Instanz mit KI-Schlüssel antwortet hier stattdessen das Modell des Betreibers.",
	},
	"es": {
		"intro":       "Soy el asistente programado de esta demo: no llamo a ningún modelo de IA y respondo siempre igual.",
		"read_thread": "Primero he leído este hilo (read_thread).",
		fakeTool:      "He seguido la habilidad «%s» (read_skill).",
		"react":       "He pedido reaccionar con 👍 (react); una regla le permite a usted confirmarlo antes.",
		"outro":       "En una instancia con clave de IA, aquí responde en su lugar el modelo del operador.",
	},
}

// scriptedAnswer says what the script did, in language (English when it
// is none of the three).
func scriptedAnswer(language string, called map[string]string) string {
	texts, ok := scriptedTexts[language]
	if !ok {
		texts = scriptedTexts["en"]
	}
	parts := []string{texts["intro"]}
	if _, ok := called["read_thread"]; ok {
		parts = append(parts, texts["read_thread"])
	}
	if skill, ok := called[fakeTool]; ok {
		parts = append(parts, fmt.Sprintf(texts[fakeTool], skill))
	}
	if _, ok := called["react"]; ok {
		parts = append(parts, texts["react"])
	}
	return strings.Join(append(parts, texts["outro"]), " ")
}
