// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
)

// An admin who switches the sandboxes or the web search off takes their
// tools from every new run; the other tools stay.
func TestASwitchedOffPartOffersNoTools(t *testing.T) {
	offered := func(on func(string) bool) map[string]bool {
		c := newCommanding(t, map[string]int{"offline": 1})
		p := &pages{native: true}
		c.fetcher, c.searcher, c.on = p, p, on
		web := true
		if _, err := c.service.Update(c.admin, c.helper.ID, assistant.Change{Web: &web}); err != nil {
			t.Fatal(err)
		}
		c.writer.Rounds = []assistanttest.Round{{Pieces: []string{"Read."}}}
		first := c.firstCall(c.askIn(c.general, "what does https://news.example.com/today say?"))
		out := map[string]bool{}
		for _, name := range []string{"run", "web_fetch", "web_search", "write_file"} {
			out[name] = offers(first, name)
		}
		return out
	}
	if got := offered(nil); !got["run"] || !got["web_fetch"] || !got["web_search"] || !got["write_file"] {
		t.Fatalf("with every part on: %v", got)
	}
	got := offered(func(part string) bool { return part != assistant.SwitchSandboxes && part != assistant.SwitchWebSearch })
	if got["run"] || got["web_fetch"] || got["web_search"] || !got["write_file"] {
		t.Errorf("with the sandboxes and the web search off: %v", got)
	}
}
