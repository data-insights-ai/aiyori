// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// toolOrder is the order tools are offered in.
var toolOrder = []string{
	"read_thread", SearchTool, HandbookTool, "react", runs.ProgressTool, runs.AskTool, showFormTool, CreatePollTool, ProposeTool, CloseTool,
	readSkillTool, runScriptTool, runs.BrowserTool, FindTools, LoadTools, CallTool,
	ListFilesTool, ReadFileTool, SearchFilesTool, WriteFileTool, EditFileTool, AttachFileTool, RunTool, WebSearchTool, WebFetchTool,
}

// Offered are the specs of the run's tools the chain lets the model see:
// the built-in ones first, then the rest that are offered from the start,
// by name. They lead the cached prompt prefix, so they stay the same in
// every round and run of a conversation while its connections do not
// change. A tool loaded on demand is never added to them: where the
// provider loads deferred tools itself (search, runs.Call.ToolSearch),
// every tool the run may load follows from the start as Deferred, by
// name, which the provider keeps out of the prefix until find_tools
// references it; elsewhere it is called through call_tool (CallTool). An
// observer's answer and an event rule's run, which no person asked for,
// get no writing tool.
func Offered(chain runs.Chain, asked chat.Asking, tools map[string]Tool, search bool) []runs.ToolSpec {
	var out []runs.ToolSpec
	rest := slices.Sorted(maps.Keys(tools))
	rest = slices.DeleteFunc(rest, func(name string) bool { return slices.Contains(toolOrder, name) })
	for _, name := range slices.Concat(toolOrder, rest) {
		t, ok := tools[name]
		if ok && !t.OnDemand() && offers(chain, asked, name, t) {
			out = append(out, t.Spec)
		}
	}
	if search {
		for _, name := range slices.Sorted(maps.Keys(tools)) {
			if loadable(chain, asked, tools, name) {
				spec := tools[name].Spec
				spec.Deferred = true
				out = append(out, spec)
			}
		}
	}
	return out
}

// ForAsker drops from tools those the API key that asked for the run may
// not have run for it (Tool.Needs, NeedsRead), so the run does no more than the key
// (ADR 0009). A dropped tool is neither offered nor run.
func ForAsker(asker identity.Principal, tools map[string]Tool) {
	maps.DeleteFunc(tools, func(_ string, t Tool) bool {
		return t.Needs != "" && !asker.Allows(t.Needs) || t.NeedsRead && !asker.Allows(identity.ScopeChatRead)
	})
}

// ForVisitor fits tools to an assistant that answers j in a direct
// conversation without being a member (chat.Access.Answering), which
// reads that conversation only up to the message that asked and writes
// only its answer (docs/explanation/assistants.md#who-pays):
//
//   - It reacts to nothing, proposes nothing for the record or a skill,
//     and shows no form and sets no follow-up or task: each would wake
//     a later run that reads past the ask. Its work ends with its answer,
//     so it posts no poll either.
//   - It does not search the workspace: while it answers, the search
//     reads the whole conversation as it, later messages too, and its
//     hits have no cursor to bound.
//   - It reads and writes nothing else the conversation holds (Inside), which
//     others change after the ask, and stores no draft for the person.
//   - It keeps no files (docs/explanation/agent-tools.md#the-workspace): a workspace would outlive its answer
//     in a conversation it is not part of.
//   - Every other tool refuses a message after the ask (a target
//     messages/<id>, its own answer aside): read_thread, a script's
//     input files, a reminder's message. read_thread reads no reply
//     after the ask.
//
// "After" is chat's order of messages, by id.
func ForVisitor(tools map[string]Tool, j chat.AnswerJob) {
	for _, name := range []string{"react", ProposeTool, ProposeSkillTool, showFormTool, CreatePollTool, scheduleFollowUpTool, SearchTool,
		ListFilesTool, ReadFileTool, SearchFilesTool, WriteFileTool, EditFileTool, AttachFileTool, RunTool} {
		delete(tools, name)
	}
	maps.DeleteFunc(tools, func(_ string, t Tool) bool { return t.Inside || t.Drafts })
	for name, t := range tools {
		prepare := t.Prepare
		if prepare == nil {
			continue
		}
		t.Prepare = func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error) {
			p, err := prepare(ctx, c)
			if err != nil || p.AsksRead || pastAsk(p.Targets, j) {
				return ToolArgs{}, cmp.Or(err, ErrOutside)
			}
			p.before = runs.NextID(j.MessageID)
			return p, nil
		}
		tools[name] = t
	}
}

// pastAsk says a target names a message after the one that asked j,
// other than j's own answer.
func pastAsk(targets []string, j chat.AnswerJob) bool {
	for _, t := range targets {
		id, err := uuid.Parse(strings.TrimPrefix(t, "messages/"))
		if err == nil && strings.HasPrefix(t, "messages/") && id != j.ReplyID && bytes.Compare(id[:], j.MessageID[:]) > 0 {
			return true
		}
	}
	return false
}

// offers says the run may be offered t, named name: the chain offers it,
// and a run nobody asked for gets no writing tool but what Unattended
// lets a workflow's step call. The loaders and
// call_tool pass by the chain: they reach only tools it offers, and the
// call of a tool through call_tool passes the rules as that tool, so a
// rule that allows only some tools leaves those reachable.
func offers(chain runs.Chain, asked chat.Asking, name string, t Tool) bool {
	return (Loads(name) || name == CallTool || chain.Offers(name)) &&
		(!t.Writes || !asked.Unasked() || t.ForStep(asked) || Unattended(chain, asked, name))
}

// ForStep says a workflow's step may call t, a writing tool, without a trust
// rule: one whose changes stay inside the conversation (Inside), where
// whoever posts sees and undoes them.
func (t Tool) ForStep(asked chat.Asking) bool { return t.Inside && asked == chat.AskedByWorkflow }

// Unattended says a run nobody asked for may still call the writing tool
// name: a workflow's assistant step, for its owner, under a trust rule
// marked "also unattended" (docs/explanation/workflows.md, "Autonomy"). An observer's answer
// and an event rule's run never write.
func Unattended(chain runs.Chain, asked chat.Asking, name string) bool {
	return asked == chat.AskedByWorkflow && chain.Unattended(name)
}
