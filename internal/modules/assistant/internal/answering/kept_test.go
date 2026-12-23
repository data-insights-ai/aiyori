// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// The rounds an answer keeps fit its row whatever its calls and results
// held: the newest stay, and each call keeps its result.
func TestKeptRoundsFitTheirRow(t *testing.T) {
	var turns []runs.Turn
	for range 12 {
		// Quotes double in JSON.
		result, big := strings.Repeat(`"`, 40_000), strings.Repeat(`"`, 150_000)
		turns = append(turns, runs.Turn{
			Text: "Writing.", Calls: []runs.ToolCall{{ID: "c", Name: "write_file", Input: map[string]any{"text": big}}},
			Results: []runs.ToolResult{{CallID: "c", Content: result}},
		})
	}
	turns = append(turns, runs.Turn{Text: "last", Calls: []runs.ToolCall{{ID: "p", Name: "run", Input: map[string]any{"command": "ls"}}}})
	got := kept(turns)
	if n := progress.StoredBytes(got); n > progress.MaxStoredTurns {
		t.Errorf("%d bytes kept", n)
	}
	if len(got) != len(turns) || got[12].Text != "last" || got[12].Calls[0].Input["command"] != "ls" ||
		got[11].Results[0].Content != turns[11].Results[0].Content {
		t.Errorf("the newest rounds changed")
	}
	if got[0].Results[0].Content != leftOut || got[0].Calls[0].Name != "write_file" || got[0].Calls[0].Input["text"] != nil || got[0].Calls[0].ID != "c" {
		t.Errorf("the oldest round %+v", got[0].Calls[0].Name)
	}
	if turns[0].Results[0].Content == leftOut || turns[0].Calls[0].Input["text"] == nil {
		t.Error("the run's own rounds changed")
	}
}
