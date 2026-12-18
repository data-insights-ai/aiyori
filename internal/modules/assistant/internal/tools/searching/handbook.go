// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package searching

import (
	"context"
	"encoding/json/v2"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// Handbook searches Aiyori's handbook as the caller in ctx
// (*handbook.Service, searchHandbook).
type Handbook interface {
	Search(ctx context.Context, q handbook.Query) (handbook.Result, error)
}

// handbookSpec is the tool's name, description and input, those of the
// MCP task tool of the same name (the mcp module).
var handbookSpec = runs.ToolSpec{
	Name: tools.HandbookTool,
	Description: "Find the sections of Aiyori's handbook that answer a question about Aiyori itself: what it can do and how to do " +
		"something in it. The handbook is in English: search with English words, and answer in the language of the person's question. " +
		"Each result has the section's link: link every section you use with it.",
	Schema: tools.ObjectSchema(map[string]any{
		"query": map[string]any{"type": "string", "minLength": 1, "maxLength": handbook.MaxQuery, "description": "The question, in English words"},
		"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": handbook.MaxLimit, "description": "How many sections; 3 when left out"},
	}, "query"),
}

// handbookInput is what search_handbook takes.
type handbookInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

// handbookSection is one section search_handbook returns.
type handbookSection struct {
	Page    string `json:"page"`
	Section string `json:"section,omitempty"`
	Link    string `json:"link"`
	Text    string `json:"text"`
}

// HandbookFor is search_handbook as asker, the person who asked for the
// run, through searchHandbook's scope: the administration pages only
// when they act as admin there. The handbook is in English; the model
// searches it in English and answers in the language of the person's
// question. It reads no conversation, so every run may have it; a key
// without assistant:read does not (Needs).
func HandbookFor(h Handbook, asker identity.Principal) tools.Tool {
	return tools.Tool{
		Spec:  handbookSpec,
		Needs: identity.ScopeAssistantRead,
		Prepare: func(_ context.Context, c *runs.ToolCall) (tools.ToolArgs, error) {
			raw, err := json.Marshal(c.Input)
			if err != nil {
				return tools.ToolArgs{}, tools.ErrToolInput
			}
			var in handbookInput
			if json.Unmarshal(raw, &in) != nil {
				return tools.ToolArgs{}, tools.ErrToolInput
			}
			return tools.ToolArgs{Input: in, Targets: []string{"handbook"}}, nil
		},
		Run: func(ctx context.Context, p tools.ToolArgs) (tools.ToolOutput, error) {
			in, ok := p.Input.(handbookInput)
			if !ok {
				return tools.ToolOutput{}, tools.ErrToolInput
			}
			ctx = identity.WithPrincipal(ctx, asker.ForOperation(identity.ScopeAssistantRead))
			r, err := h.Search(ctx, handbook.Query{Q: in.Query, Limit: in.Limit})
			if errors.Is(err, assistant.ErrInvalidInput) {
				return tools.ToolOutput{}, tools.ErrToolInput
			}
			if err != nil {
				return tools.ToolOutput{}, err
			}
			found := make([]handbookSection, len(r.Sections))
			texts := make([]string, len(r.Sections))
			for i, s := range r.Sections {
				found[i] = handbookSection{Page: s.Page, Section: s.Heading, Link: s.Link}
				texts[i] = s.Text
			}
			return tools.ToolOutput{Texts: texts, Encode: func(texts []string) (string, error) {
				for i := range found {
					found[i].Text = texts[i]
				}
				b, err := json.Marshal(map[string]any{"sections": found})
				return string(b), err
			}}, nil
		},
	}
}

// WithHandbook offers a run search_handbook as asker through h; none
// without one.
func WithHandbook(h Handbook, asker identity.Principal, set map[string]tools.Tool) {
	if h != nil {
		set[tools.HandbookTool] = HandbookFor(h, asker)
	}
}
