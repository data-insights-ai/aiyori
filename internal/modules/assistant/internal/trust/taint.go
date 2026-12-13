// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust

import (
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// Taint names the tools whose results turns hold, but those that load
// tools on demand: they return the run's own tool names and the
// descriptions the connectors give them, which a loaded tool's
// definition carries anyway. A call after any other result is tainted:
// what the model read may steer it.
func Taint(turns []runs.Turn) []string {
	var out []string
	for _, t := range turns {
		for _, res := range t.Results {
			c, ok := t.CallOf(res.CallID)
			switch {
			case !ok:
				out = append(out, "unknown")
			case !tools.Loads(c.Name):
				out = append(out, tools.Named(c).Name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Words are the person's own words in an answer: the message that asked
// (asking), the answer to the question the run resumes after (reply),
// and their answers to its questions (ask_person) in turns.
func Words(asking, reply string, turns []runs.Turn) []string {
	out := []string{asking}
	if reply != "" {
		out = append(out, reply)
	}
	for _, t := range turns {
		for _, res := range t.Results {
			if c, ok := t.CallOf(res.CallID); ok && c.Name == runs.AskTool && !res.IsError {
				out = append(out, res.Content)
			}
		}
	}
	return out
}
