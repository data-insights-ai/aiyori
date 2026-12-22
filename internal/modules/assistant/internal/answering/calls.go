// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// calls makes the calls of a round one after the other and adds them with
// their results to turn; stop says one waits, or the run's end cut them
// off. The rounds are kept after each call that wrote, so no job makes it
// again.
func (r *looping) calls(runCtx context.Context, turn runs.Turn, calls []runs.ToolCall) (runs.Turn, Ending, bool) {
	for i, c := range calls {
		if err := runCtx.Err(); err != nil {
			return turn, Ending{Failed: err}, true
		}
		r.inRound = turn
		r.current = append(slices.Clone(r.Call.Turns), runs.Turn{
			Text: turn.Text, Calls: append(slices.Clone(turn.Calls), c), Results: turn.Results, JudgeStreak: r.streak,
		})
		u := r.use(runCtx, &c, false)
		turn.Calls = append(turn.Calls, c)
		turn.JudgeStreak = r.streak
		if u.wait {
			return turn, Ending{wait: &pending{call: u.call, used: u, turns: append(slices.Clone(r.Call.Turns), turn)}}, true
		}
		if err := runCtx.Err(); err != nil && u.result.IsError {
			// Cut off in the call: it may have run, as its beginning says.
			return turn, Ending{Failed: err}, true
		}
		turn.Results = append(turn.Results, u.result)
		if u.wrote && i < len(calls)-1 { // after the last, the round is kept
			r.ran(runCtx, append(slices.Clone(r.Call.Turns), turn))
		}
	}
	return turn, Ending{}, false
}

// repeated refuses every call of a round whose calls repeat an id: a
// result could not be tied to one call, so none runs (Turn.CallOf).
func (r *looping) repeated(ctx context.Context, turn runs.Turn, calls []runs.ToolCall) runs.Turn {
	for _, c := range calls {
		n := tools.Named(c)
		r.audit(ctx, runs.HookCall{Tool: n.Name, Writes: r.Tools[n.Name].Writes}, "denied", nil)
		turn.Calls = append(turn.Calls, c)
		turn.Results = append(turn.Results, runs.ToolResult{CallID: c.ID, Content: resultRepeated, IsError: true})
	}
	return turn
}
