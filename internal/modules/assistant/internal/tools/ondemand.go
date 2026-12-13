// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Source is a connector as the run's index names it (Index): a remote
// server by its catalog title, or a group of a built-in connector's tools,
// with the asking person's accounts its tools may use. A tool with one is
// loaded on demand (ADR 0029): its schema costs nothing until the run
// loads it.
type Source struct {
	Name     string
	Accounts []string
}

// The tools that load the others.
const (
	FindTools = "find_tools"
	LoadTools = "load_tools"
)

const (
	// maxFound bounds the tools one find_tools returns, maxLoad those one
	// load_tools loads: each loaded schema stays in the conversation.
	maxFound = 15
	maxLoad  = 20
	// maxFoundLine bounds a found tool's line, maxFindQuery a query.
	maxFoundLine = 200
	maxFindQuery = 200
	// MaxLoaderCalls bounds the calls of find_tools and load_tools in a
	// run, which the run's tool calls (AI_MAX_TOOL_CALLS) do not count.
	MaxLoaderCalls = 6
	// maxLoadedBytes bounds the loaded tools' definitions of a run, as
	// JSON (about 15000 tokens), which load_tools returns and the
	// conversation then carries.
	maxLoadedBytes = 60_000
	// loaderTarget is what rules and the audit see of both loaders'
	// calls: never a tool's own target, which its call is checked on.
	loaderTarget = "tool-search"
)

// foundCall is the input of find_tools and load_tools.
type foundCall struct {
	Query string   `json:"query,omitempty"`
	Names []string `json:"names,omitempty"`
}

var findSpec = runs.ToolSpec{
	Name: FindTools,
	Description: "Search the tools of the connectors your index lists by words: what a tool should do, or a connector's name. " +
		"Returns each match's name, connector and what it does; load_tools loads those you need.",
	Schema: ObjectSchema(map[string]any{
		"query": map[string]any{"type": "string", "minLength": 1, "maxLength": maxFindQuery, "description": "Words for what the tool does, or a connector's name"},
	}, "query"),
}

// findLoadingSpec is find_tools where the provider loads deferred tools itself
// (runs.Call.ToolSearch): it loads what it finds, and there is no
// load_tools.
var findLoadingSpec = runs.ToolSpec{
	Name: FindTools,
	Description: "Search the tools of the connectors your index lists by words: what a tool should do, or a connector's name. " +
		"Returns each match's name, connector and what it does, and loads the matches: call them by their names from your next step on.",
	Schema: findSpec.Schema,
}

var loadSpec = runs.ToolSpec{
	Name: LoadTools,
	Description: "Load connector tools by name, as find_tools returned them. Returns each loaded tool's description and inputSchema; " +
		"call it with call_tool from your next step on. Load only what the task needs.",
	Schema: ObjectSchema(map[string]any{
		"names": map[string]any{"type": "array", "minItems": 1, "maxItems": maxLoad, "uniqueItems": true, "items": map[string]any{"type": "string"}},
	}, "names"),
}

// OnDemand says the run loads t before it calls it.
func (t Tool) OnDemand() bool { return t.From.Name != "" && !t.Loaded }

// offers says the run may be offered t, named name: the chain offers it,
// and a run nobody asked for gets no writing tool. The loaders and
// call_tool pass by the chain: they reach only tools it offers, and the
// call of a tool through call_tool passes the rules as that tool, so a
// rule that allows only some tools leaves those reachable.
func offers(chain runs.Chain, asked chat.Asking, name string, t Tool) bool {
	return (Loads(name) || name == CallTool || chain.Offers(name)) && (!t.Writes || !asked.Unasked())
}

// loadable says set holds name as a tool the run may load.
func loadable(chain runs.Chain, asked chat.Asking, set map[string]Tool, name string) bool {
	t, ok := set[name]
	return ok && t.OnDemand() && offers(chain, asked, name, t)
}

// WithLoading adds the tools that load the others to set when it holds a
// tool to load: find_tools, and where the provider does not load deferred
// tools itself (search false, runs.Call.ToolSearch) load_tools and
// call_tool. It comes after every filter of set (ForAsker, ForVisitor), as
// both reach only what set still holds and the chain offers: loading
// never widens what a run may call.
func WithLoading(chain runs.Chain, asked chat.Asking, set map[string]Tool, search bool) {
	if !slices.ContainsFunc(slices.Collect(maps.Keys(set)), func(n string) bool { return loadable(chain, asked, set, n) }) {
		return
	}
	spec := findSpec
	if search {
		spec = findLoadingSpec
	}
	set[FindTools] = Tool{
		Spec: spec,
		Prepare: func(_ context.Context, c *runs.ToolCall) (ToolArgs, error) {
			in, err := foundInput(c)
			if err != nil || strings.TrimSpace(in.Query) == "" || len([]rune(in.Query)) > maxFindQuery {
				return ToolArgs{}, ErrToolInput
			}
			return ToolArgs{found: in, Targets: []string{loaderTarget}}, nil
		},
		Run: func(_ context.Context, p ToolArgs) (ToolOutput, error) {
			out, names := found(chain, asked, set, p.found.Query)
			if search {
				return referenced(chain, asked, set, p, out, names)
			}
			return encoded(out)
		},
	}
	if search {
		return
	}
	set[CallTool] = Tool{Spec: callSpec} // the answer loop runs the tool it names (Dispatched)
	set[LoadTools] = Tool{
		Spec: loadSpec,
		Prepare: func(_ context.Context, c *runs.ToolCall) (ToolArgs, error) {
			in, err := foundInput(c)
			if err != nil || len(in.Names) == 0 || len(in.Names) > maxLoad {
				return ToolArgs{}, ErrToolInput
			}
			return ToolArgs{found: in, Targets: []string{loaderTarget}}, nil
		},
		Run: func(_ context.Context, p ToolArgs) (ToolOutput, error) {
			return encoded(loadResult(chain, asked, set, p))
		},
	}
}

// loadedTool is a tool's definition as load_tools returns it. Its
// description and schema are the connector's own words (a remote
// server's are untrusted): material like any tool result.
type loadedTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// loadResult is what a load_tools call p returns: the definitions of the
// tools it names that are loaded now, those set does not offer, and those
// the run's budget (maxLoadedBytes) left out.
func loadResult(chain runs.Chain, asked chat.Asking, set map[string]Tool, p ToolArgs) map[string]any {
	unknown := []string{}
	for _, n := range p.found.Names {
		if !loadable(chain, asked, set, n) {
			unknown = append(unknown, n)
		}
	}
	added, over := admitted(chain, asked, set, p.Loaded, p.found.Names)
	defs := []loadedTool{}
	for _, n := range p.found.Names {
		if slices.Contains(added, n) || slices.Contains(p.Loaded, n) {
			defs = append(defs, loadedTool{Name: n, Description: set[n].Spec.Description, InputSchema: set[n].Spec.Schema})
		}
	}
	out := map[string]any{"loaded": defs, "notFound": unknown, "note": "Call the loaded tools with call_tool from your next step on."}
	if len(over) > 0 {
		out["notLoaded"] = over
		out["note"] = "Call the loaded tools with call_tool from your next step on. " +
			"The tools in notLoaded would pass what this answer may load; finish with what you have."
	}
	return out
}

func foundInput(c *runs.ToolCall) (foundCall, error) {
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return foundCall{}, ErrToolInput
	}
	var in foundCall
	if json.Unmarshal(raw, &in) != nil {
		return foundCall{}, ErrToolInput
	}
	return in, nil
}

func encoded(v any) (ToolOutput, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return ToolOutput{}, err
	}
	return Plain(string(b)), nil
}

// Loaded are the tools of set the run loaded in turns, in the order it
// loaded them, each once: the names each load_tools call that ran loaded
// and those each find_tools result referenced (a result that is no error
// names its call, and no other call of its round has its id), that set
// still holds and the chain offers. Past maxLoadedBytes a
// load adds no more. They follow from the turns alone, so a run that
// resumes after a confirmation or its sandbox has what it loaded before.
func Loaded(chain runs.Chain, asked chat.Asking, set map[string]Tool, turns []runs.Turn) []string {
	var out []string
	for _, turn := range turns {
		for _, r := range turn.Results {
			c, ok := turn.CallOf(r.CallID)
			if !ok || r.IsError {
				continue
			}
			added, _ := admitted(chain, asked, set, out, loadedBy(c, r))
			out = append(out, added...)
		}
	}
	return out
}

// loadedBy are the names call c's result r loads: a load_tools call's
// names, or the references of find_tools' result, which only the run
// writes; none for any other call.
func loadedBy(c runs.ToolCall, r runs.ToolResult) []string {
	switch c.Name {
	case LoadTools:
		if in, err := foundInput(&c); err == nil {
			return in.Names
		}
	case FindTools:
		return r.References
	}
	return nil
}

// Loads says name is a tool that loads others: find_tools or load_tools.
func Loads(name string) bool { return name == FindTools || name == LoadTools }

// admitted are those of names a load adds to loaded, in order: tools the
// run may load, not loaded yet, while the definitions of all loaded stay
// within maxLoadedBytes; over are those the bound left out.
func admitted(chain runs.Chain, asked chat.Asking, set map[string]Tool, loaded, names []string) (added, over []string) {
	added, over = []string{}, []string{}
	size := 0
	for _, n := range loaded {
		size += specSize(set[n].Spec)
	}
	for _, n := range names {
		if !loadable(chain, asked, set, n) || slices.Contains(loaded, n) || slices.Contains(added, n) {
			continue
		}
		if s := specSize(set[n].Spec); size+s <= maxLoadedBytes {
			size += s
			added = append(added, n)
		} else {
			over = append(over, n)
		}
	}
	return added, over
}

// specSize is what a loaded definition adds to the conversation, as JSON.
func specSize(s runs.ToolSpec) int {
	b, err := json.Marshal(s)
	if err != nil {
		return maxLoadedBytes + 1
	}
	return len(b)
}

// CallTool calls a tool the run loaded on demand by its name and input.
//
// The provider never sees a loaded tool's definition in its tools: they
// lead the cached prompt prefix (tools, system, messages), so a tool
// added there would rewrite the cache of the system prompt and the whole
// conversation on every load. The run's tools stay the same from the
// first round on (runs.Call.Tools), load_tools returns the loaded
// definitions as its result, and the model calls them through call_tool.
// The trade-off: the provider no longer constrains a loaded tool's input
// by its schema, so the run checks the input against it before the call
// runs (CheckInput), and the model reads why one does not match.
const CallTool = "call_tool"

// maxSchemaError bounds what the model reads of an input that does not
// match its tool's schema.
const maxSchemaError = 1000

var callSpec = runs.ToolSpec{
	Name: CallTool,
	Description: "Call a tool load_tools loaded, from the step after its load on: its name and its input, " +
		"which must match the inputSchema load_tools returned for it.",
	Schema: ObjectSchema(map[string]any{
		"name":  map[string]any{"type": "string", "minLength": 1, "description": "The loaded tool's name"},
		"input": map[string]any{"type": "object", "description": "The tool's input, as its inputSchema describes it"},
	}, "name", "input"),
}

// dispatchCall is the input of call_tool.
type dispatchCall struct {
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

// Dispatched is the call of the tool a call_tool call names, with c's id
// and signature, so its result answers c. Every rule, the audit and every
// confirmation see this call, as they would a direct one.
func Dispatched(c runs.ToolCall) (runs.ToolCall, error) {
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return runs.ToolCall{}, ErrToolInput
	}
	var in dispatchCall
	if json.Unmarshal(raw, &in) != nil || strings.TrimSpace(in.Name) == "" || in.Name == CallTool {
		return runs.ToolCall{}, ErrToolInput
	}
	if in.Input == nil {
		in.Input = map[string]any{}
	}
	return runs.ToolCall{ID: c.ID, Name: in.Name, Input: in.Input, Signature: c.Signature}, nil
}

// DispatchInput is the input of the call_tool call that calls inner: what
// the conversation keeps of it once inner's input is canonical.
func DispatchInput(inner runs.ToolCall) map[string]any {
	return map[string]any{"name": inner.Name, "input": inner.Input}
}

// CheckInput checks input against t's schema, the connector's own, which
// the provider never saw (CallTool); the model reads what does not match.
func (t Tool) CheckInput(input map[string]any) error {
	err := t.Spec.CheckInput(input)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, runs.ErrUncheckable):
		return refusal{"This tool's input schema cannot be checked, so it cannot be called."}
	}
	msg := "The input does not match the tool's inputSchema: " + err.Error()
	if r := []rune(msg); len(r) > maxSchemaError {
		msg = string(r[:maxSchemaError-1]) + "…"
	}
	return refusal{msg}
}

// referenced is find_tools' result where the provider loads deferred
// tools itself (runs.Call.ToolSearch): it references the matches the
// run may still load within maxLoadedBytes, which the provider then
// expands into their definitions, and names every match that is loaded
// now, so the model calls it by name from its next round on (Loaded).
// RunNote says the same without the connectors' descriptions.
func referenced(chain runs.Chain, asked chat.Asking, set map[string]Tool, p ToolArgs, out map[string]any, names []string) (ToolOutput, error) {
	added, over := admitted(chain, asked, set, p.Loaded, names)
	out["loaded"] = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !slices.Contains(added, n) && !slices.Contains(p.Loaded, n) })
	if len(over) > 0 {
		out["notLoaded"] = over
		out["loadNote"] = "The tools in notLoaded would pass what this answer may load; finish with what you have."
	}
	o, err := encoded(out)
	if err != nil {
		return o, err
	}
	// The names and the run's own notes, without the connectors' words.
	note := map[string]any{"found": names, "loaded": out["loaded"]}
	for _, k := range []string{"note", "notLoaded", "loadNote"} {
		if v, ok := out[k]; ok {
			note[k] = v
		}
	}
	raw, err := json.Marshal(note, json.Deterministic(true))
	o.References, o.RunNote = added, string(raw)
	return o, err
}

// Named is the call c makes of a tool: the one a call_tool call names,
// for the audit of a call that never ran and the taint of its result; c
// itself otherwise.
func Named(c runs.ToolCall) runs.ToolCall {
	if c.Name != CallTool {
		return c
	}
	if inner, err := Dispatched(c); err == nil {
		return inner
	}
	return c
}
