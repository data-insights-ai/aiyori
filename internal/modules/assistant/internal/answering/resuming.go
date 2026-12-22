// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// resumed are the turns a resumed run starts with: those its
// confirmation kept, the last ending with the decided call's result, run
// now if the person confirmed it or its sandbox run ended. A confirmed
// script that has not run yet waits for its sandbox (pending). The calls
// they hold count against the run's limit.
func (r *looping) resumed(ctx context.Context, c runs.Confirmation) ([]runs.Turn, *pending) {
	turns := slices.Clone(c.Turns)
	if len(turns) == 0 {
		turns = []runs.Turn{{Calls: []runs.ToolCall{c.Call}}}
	}
	r.streak = turns[len(turns)-1].JudgeStreak
	for _, t := range turns {
		for _, c := range t.Calls {
			r.count(c.Name)
		}
	}
	// The decided call was made with what the rounds before it loaded.
	r.load(turns[:len(turns)-1])
	r.used-- // the decided call, which use counts again
	result, wait := r.decided(ctx, c)
	if wait != nil {
		wait.turns = turns
		return turns, wait
	}
	last := &turns[len(turns)-1]
	last.Results = append(slices.Clone(last.Results), result)
	r.load(turns)
	r.Call.NoMoreTools = r.used >= r.Limits.MaxToolCalls
	return turns, nil
}

// decided is the result of a decided call: run now with the person's yes
// (and their answer to a question), or refused; a confirmed script that
// has not run yet waits for its sandbox.
func (r *looping) decided(ctx context.Context, c runs.Confirmation) (runs.ToolResult, *pending) {
	if c.State != runs.ConfirmationConfirmed {
		r.used++
		r.audit(ctx, runs.HookCall{Tool: c.Call.Name, Targets: []string{c.Target}, Writes: r.Tools[c.Call.Name].Writes}, "refused", nil)
		content := resultRefused
		if c.Call.Name == runs.AskTool {
			content = resultNotAnswered
		}
		return runs.ToolResult{CallID: c.Call.ID, Content: content, IsError: true}, nil
	}
	r.yes = c.ID
	if c.ReadGranted {
		r.granted = c.ID
	}
	r.reply, r.decidedBy = c.Answer, decidedByPerson
	if c.Kind == runs.ConfirmationSandbox {
		r.decidedBy = c.Ask.DecidedBy
	}
	call := c.Call
	u := r.use(ctx, &call, true)
	if u.wait {
		return runs.ToolResult{}, &pending{call: u.call, used: u}
	}
	return u.result, nil
}
