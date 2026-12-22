// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"testing"

	llm "github.com/bds421/rho-llm"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The search's pages come each once, with the model's short answer; the
// search is Anthropic's alone.
func TestASearchsPagesComeOnce(t *testing.T) {
	got := resultsOf(&llm.Response{Content: " Go 1.27 is out. ", Parts: []llm.ContentPart{
		{Type: llm.ContentText, Text: "ignored"},
		{Type: llm.ContentServerToolResult, WebSearchResults: []llm.WebSearchResult{
			{URL: "https://go.dev", Title: "Go"}, {URL: "https://go.dev", Title: "Go again"},
		}},
		{Type: llm.ContentServerToolResult, WebSearchResults: []llm.WebSearchResult{{URL: "https://go.dev/blog", Title: "Blog", PageAge: "1 day"}}},
	}})
	if got.Summary != "Go 1.27 is out." || len(got.Results) != 2 || got.Results[1].Age != "1 day" {
		t.Errorf("results %+v", got)
	}
	if !SearchesNatively("anthropic") || SearchesNatively("openai") {
		t.Error("a native search where rho-llm runs none")
	}
}

// A result with images reaches the model as its text and the images.
func TestAResultsImagesGoWithItsText(t *testing.T) {
	msgs := roundOf(runs.Turn{Calls: []runs.ToolCall{{ID: "c", Name: "read_file"}}, Results: []runs.ToolResult{
		{CallID: "c", Content: `{"path":"chart.png"}`, Images: []runs.Image{{MediaType: "image/png", Data: []byte{1, 2}}}},
	}}, nil)
	parts := msgs[1].Content[0].ToolResultParts
	if len(parts) != 2 || parts[0].Text != `{"path":"chart.png"}` ||
		parts[1].Source == nil || parts[1].Source.MediaType != "image/png" || parts[1].Source.Data != "AQI=" {
		t.Errorf("parts %+v", parts)
	}
}

// Aiyori's own part of a call's id stays here: the provider reads the id
// it made, on the call, its result and the note on it.
func TestTheProviderReadsTheIdItMade(t *testing.T) {
	calls := runs.Owned([]runs.ToolCall{{ID: "toolu_1", Name: "find_tools"}})
	msgs := roundOf(runs.Turn{Calls: calls, Results: []runs.ToolResult{
		{CallID: calls[0].ID, Content: "{}", References: []string{"mail_send"}, RunNote: "found"},
	}}, map[string]bool{"mail_send": true})
	result := msgs[1].Content
	if msgs[0].Content[0].ToolUseID != "toolu_1" || len(result) != 2 || result[0].ToolResultID != "toolu_1" ||
		result[1].Text != "The result of call toolu_1: found" {
		t.Errorf("messages %+v", msgs)
	}
}
