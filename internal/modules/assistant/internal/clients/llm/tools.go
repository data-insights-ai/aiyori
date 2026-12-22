// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"encoding/base64"
	"encoding/json/v2"
	"slices"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// request is c as rho-llm takes it: the conversation as turns, each of
// its parts a block of its own, then each round of tool use as the
// model's turn with its calls and a user turn with their results. A result with references
// (Call.ToolSearch) is only its tool_reference parts; its text follows the
// round's results (roundOf). With
// c.Cache the system prompt (after the tools) and the marked parts are
// cache breakpoints with that lifetime, and the newest round's last block
// one of five minutes, so each round reads the one before from the cache.
// The tools and the tool choice are the same in every round: a run out of
// tool calls reads assistant.NoMoreToolsNote after the newest results
// instead. A deferred tool (c.ToolSearch) carries no cache marker of its
// own: the system prompt's marks the prefix, which the provider renders
// without the deferred tools, so loading one rewrites no cache.
func request(c runs.Call) llm.Request {
	req := llm.Request{
		Model: c.Model, System: c.System, MaxTokens: c.MaxTokens, Messages: conversation(c),
		SystemCacheControl: c.Cache != "", SystemCacheTTL: ttl(c.Cache),
	}
	// deferred are the tools a reference may name: the request's own
	// deferred tools, where the provider loads them (c.ToolSearch).
	deferred := map[string]bool{}
	for _, t := range c.Tools {
		req.Tools = append(req.Tools, llm.Tool{Name: t.Name, Description: t.Description, InputSchema: t.Schema, DeferLoading: t.Deferred})
		if c.ToolSearch && t.Deferred {
			deferred[t.Name] = true
		}
	}
	for _, turn := range c.Turns {
		req.Messages = append(req.Messages, roundOf(turn, deferred)...)
	}
	if n := len(req.Messages); len(c.Turns) > 0 {
		last := &req.Messages[n-1].Content
		if c.Cache != "" {
			// Five minutes cover the next round; the conversation's longer
			// lifetime is for its next answer, which sends no rounds. Being
			// the last breakpoint, it may be shorter than those before it.
			(*last)[len(*last)-1].CacheControl = true
		}
		if c.NoMoreTools && req.Messages[n-1].Role == llm.RoleUser {
			*last = append(*last, llm.ContentPart{Type: llm.ContentText, Text: runs.NoMoreToolsNote})
		}
	}
	return req
}

// roundOf is one round of tool use: the model's turn with its text and
// calls, and the user turn with their results when it has any.
func roundOf(turn runs.Turn, deferred map[string]bool) []llm.Message {
	model := llm.Message{Role: llm.RoleAssistant}
	if turn.Text != "" {
		model.Content = append(model.Content, llm.ContentPart{Type: llm.ContentText, Text: turn.Text})
	}
	for _, call := range turn.Calls {
		model.Content = append(model.Content, llm.ContentPart{
			Type: llm.ContentToolUse, ToolUseID: runs.ProviderCallID(call.ID), ToolName: call.Name, ToolInput: call.Input, ThoughtSignature: call.Signature,
		})
	}
	if len(turn.Results) == 0 {
		return []llm.Message{model}
	}
	results := llm.Message{Role: llm.RoleUser}
	var after []llm.ContentPart
	for _, r := range turn.Results {
		part := llm.ContentPart{Type: llm.ContentToolResult, ToolResultID: runs.ProviderCallID(r.CallID), ToolResultContent: r.Content, IsError: r.IsError}
		// A reference goes only to a tool this request defers: a resumed run
		// rebuilds its tools, which may have lost one, or runs on a model
		// without tool search, and the result's text stands alone then.
		refs := slices.DeleteFunc(slices.Clone(r.References), func(n string) bool { return !deferred[n] })
		switch {
		case len(refs) > 0:
			// Only the tool_reference blocks, the shape Anthropic documents
			// for a custom tool search's result; the provider expands each
			// into the deferred tool's definition (Call.ToolSearch). The
			// run's own note on it (RunNote, no connector's words: this text
			// is outside any tool result) follows the round's results.
			part.ToolResultContent = ""
			for _, name := range refs {
				part.ToolResultParts = append(part.ToolResultParts, llm.NewToolReference(name))
			}
			after = append(after, llm.ContentPart{Type: llm.ContentText, Text: "The result of call " + runs.ProviderCallID(r.CallID) + ": " + r.RunNote})
		case len(r.Images) > 0:
			// The text first, then the images; a provider that takes no
			// image in a result reads the text alone, which names them.
			part.ToolResultParts = append(part.ToolResultParts, llm.ContentPart{Type: llm.ContentText, Text: r.Content})
			for _, img := range r.Images {
				part.ToolResultParts = append(part.ToolResultParts, llm.ContentPart{
					Type: llm.ContentImage, Source: &llm.ImageSource{Type: "base64", MediaType: img.MediaType, Data: base64.StdEncoding.EncodeToString(img.Data)},
				})
			}
		}
		results.Content = append(results.Content, part)
	}
	// Text goes after every result of the turn, as Anthropic requires the
	// results first; NoMoreToolsNote follows it (request).
	results.Content = append(results.Content, after...)
	return []llm.Message{model, results}
}

// toolCall is a call the model made, its input as a JSON object.
func toolCall(tc *llm.ToolCall) *runs.ToolCall {
	out := runs.ToolCall{ID: tc.ID, Name: tc.Name, Signature: tc.ThoughtSignature}
	switch in := tc.Input.(type) {
	case map[string]any:
		out.Input = in
	default:
		if raw, err := json.Marshal(in); err == nil {
			_ = json.Unmarshal(raw, &out.Input)
		}
	}
	out = out.Storable()
	return &out
}

// conversation is c's messages as turns: consecutive parts of one side
// are one turn, so the turns alternate as providers require. Once c has
// rounds of tool use, the marks on the assistant's own parts yield their
// breakpoints to the newest round (assistant.Call.Cache).
func conversation(c runs.Call) []llm.Message {
	var out []llm.Message
	for _, m := range c.Messages {
		role := llm.RoleUser
		if m.Own {
			role = llm.RoleAssistant
		}
		block := llm.ContentPart{Type: llm.ContentText, Text: m.Text}
		if m.Cache && c.Cache != "" && (!m.Own || len(c.Turns) == 0) {
			block.CacheControl, block.CacheTTL = true, ttl(c.Cache)
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, block)
			continue
		}
		out = append(out, llm.Message{Role: role, Content: []llm.ContentPart{block}})
	}
	return out
}

// ttl is rho-llm's name of a cache lifetime.
func ttl(t runs.CacheTTL) string {
	if t == runs.CacheHour {
		return llm.CacheTTL1h
	}
	return ""
}

// ToolSearch implements assistant.Writer: the model's reviewed
// capabilities in rho-llm's registry say it loads deferred tools
// (Anthropic's tool search). An unknown model, the fake and the scripted
// provider do not.
func (p *Provider) ToolSearch(provider, model string) bool {
	profile, err := llm.ResolveCapabilityProfile(llm.Config{Provider: provider, Model: model})
	return err == nil && profile.Capabilities.Supports(llm.CapabilityToolSearch)
}
