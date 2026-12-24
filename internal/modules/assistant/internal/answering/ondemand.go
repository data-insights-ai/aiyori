// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// resultDirect is what the model reads of a call_tool call that names a
// tool offered from the start.
const resultDirect = "This tool is offered to you directly; call it by its name, not through call_tool."

// dispatched runs a call_tool call c as the call of the tool it names
// (tools.Dispatched): the rules, the audit, a confirmation and the limits
// see that tool exactly as a direct call of it, and a tool not loaded is
// refused as one; a name that is no tool is refused as call_tool, as the
// audit records no name the model made up. c keeps the canonical input,
// as the conversation does.
func (r *looping) dispatched(ctx context.Context, c *runs.ToolCall, confirmed bool) usedCall {
	inner, err := tools.Dispatched(*c)
	content := ""
	switch t, known := r.Tools[inner.Name]; {
	case err != nil:
		content = tools.ToolError(err)
	case !known:
		// audited as call_tool: the name is the model's own string
		content = resultUnknown
	case !t.OnDemand():
		content = resultDirect
	}
	if content != "" {
		r.audit(ctx, runs.HookCall{Tool: c.Name}, "failed", nil)
		return usedCall{result: runs.ToolResult{CallID: c.ID, Content: content, IsError: true}, call: *c}
	}
	u := r.use(ctx, &inner, confirmed)
	c.Input = tools.DispatchInput(inner)
	return u
}

// use runs one call (run), or the call of the tool a call_tool call names
// (dispatched), where the run offers it: with the provider's own tool
// search (Call.ToolSearch) a call_tool call is no tool, whatever the model
// or a resumed run's turns hold.
func (r *looping) use(ctx context.Context, c *runs.ToolCall, confirmed bool) usedCall {
	if c.Name == tools.CallTool && !r.Call.ToolSearch {
		return r.dispatched(ctx, c, confirmed)
	}
	u := r.run(ctx, c, confirmed)
	u.call = *c
	return u
}

// load sets the tools loaded on demand in turns (tools.Loaded): a call of
// one goes through call_tool from the round after its load_tools on, and
// a call of one not loaded is refused. The offered tools stay as they
// are (runs.Call.Tools).
func (r *looping) load(turns []runs.Turn) {
	r.loaded = tools.Loaded(r.Chain, r.asked, r.Tools, turns)
}

// count counts a call that runs: a loader's apart from the tool calls.
func (r *looping) count(name string) {
	if tools.Loads(name) {
		r.loaders++
	} else {
		r.used++
	}
}

// prepare parses c's input for t (Tool.Prepare). A tool loaded on demand
// has its input checked against its schema first, however it was loaded:
// the provider's own check, where it loads deferred tools, is not one
// Aiyori relies on. A loader learns what the run loaded so far.
func (r *looping) prepare(ctx context.Context, c *runs.ToolCall, t tools.Tool) (tools.ToolArgs, error) {
	if t.OnDemand() {
		if err := t.CheckInput(c.Input); err != nil {
			return tools.ToolArgs{}, err
		}
	}
	p, err := t.Prepare(ctx, c)
	if err == nil && tools.Loads(c.Name) {
		p.Loaded = tools.Loaded(r.Chain, r.asked, r.Tools, append(slices.Clone(r.Call.Turns), r.inRound))
	}
	if err == nil && (c.Name == tools.ProposeTool || t.Inside || t.Drafts) {
		p.Material = slices.Concat(r.Read, tools.ResultsRead(append(slices.Clone(r.Call.Turns), r.inRound)))
	}
	return p, err
}
