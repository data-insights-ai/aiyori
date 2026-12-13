// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"net/url"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A URL carries data when it has a path, a query or a fragment; a bare
// host does not.
func TestAURLCarriesDataInItsPathOrQuery(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://example.com": false, "https://example.com/": false, "https://example.com/x": true,
		"https://example.com/?q=secret": true, "https://example.com#s": true,
	} {
		u, _ := url.Parse(raw)
		if carries(u) != want {
			t.Errorf("%s: %v", raw, !want)
		}
	}
}

// A browser call names the hosts it opens, whether a URL carries data,
// and a form for each page it types or chooses into, which no rule for a
// host covers.
func TestABrowserCallNamesTheFormsItTypesInto(t *testing.T) {
	ds, payload := browserDestinations([]runs.BrowserStep{
		{Action: "navigate", URL: "https://shop.example"},
		{Action: "type", Target: "#q", Text: "numbers"},
		{Action: "type", Target: "#r", Text: "more"},
		{Action: "click", Target: "#go"},
	})
	if payload || len(ds) != 2 || ds[0].Target() != "host:shop.example" || ds[1].Kind != runs.DestinationForm || ds[1].Matchable() || !ds[1].Unnamed() {
		t.Errorf("%+v %v", ds, payload)
	}
	if _, payload := browserDestinations([]runs.BrowserStep{{Action: "navigate", URL: "https://shop.example/search?q=x"}}); !payload {
		t.Error("a URL with a query carries no data")
	}
}

// A command with internet sends out what no destination shows, so every
// broad rule judges it; one without network does not send out.
func TestACommandWithInternetIsOpaque(t *testing.T) {
	a := &Kit{Command: runs.Resources{Timeout: time.Minute}}
	for _, internet := range []bool{true, false} {
		call := &runs.ToolCall{ID: "1", Name: RunTool, Input: map[string]any{"command": "curl https://example.com", "internet": internet}}
		p, err := a.commandArgs(t.Context(), chat.AnswerJob{}, true, call)
		if err != nil || p.Opaque != internet || p.Outbound != internet || p.Asks != internet {
			t.Errorf("internet %v: %+v %v", internet, p, err)
		}
	}
}
