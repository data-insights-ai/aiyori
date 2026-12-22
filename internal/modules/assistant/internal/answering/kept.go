// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// The bytes of an answer's earlier rounds that are kept with it, the
// newest first; past them a result says it was left out and a round loses
// its text and its calls' input, so the stored rounds stay within their row while the model
// still knows what ran.
const (
	keptResults = 200_000
	keptCalls   = 600_000
)

// leftOut is what the model reads of a result that was not kept, and
// leftOutInput of a call's input.
const (
	leftOut      = "(This result was not kept when the answer paused; read it again if you need it.)"
	leftOutInput = "This input was not kept when the answer paused."
)

// storable says a call that waits fits its confirmation, with what the
// person is asked.
func storable(c runs.ToolCall, ask runs.Ask) bool {
	return max(progress.StoredBytes(c), progress.StoredBytes(ask)) <= progress.MaxStoredCall
}

// kept are turns as they are stored with an answer.
func kept(turns []runs.Turn) []runs.Turn {
	out := make([]runs.Turn, len(turns))
	results, calls := keptResults, keptCalls
	for i := len(turns) - 1; i >= 0; i-- {
		out[i] = turns[i]
		out[i].Results = slices.Clone(turns[i].Results)
		for k, res := range out[i].Results {
			if results -= progress.StoredBytes(res); results < 0 {
				out[i].Results[k].Content = leftOut
			}
		}
		if calls -= progress.StoredBytes(turns[i].Text); calls < 0 {
			out[i].Text = ""
		}
		out[i].Calls = slices.Clone(turns[i].Calls)
		for k, c := range out[i].Calls {
			if calls -= progress.StoredBytes(c); calls < 0 {
				out[i].Calls[k].Input = map[string]any{"note": leftOutInput}
			}
		}
	}
	return out
}
