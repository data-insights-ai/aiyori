// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// toolset builds a run's tools: the built-in ones of the kit, report_progress
// and ask_person (progress.go), the skills, connectors and modules' tools
// the run's scope reaches, and the rules each call of them passes.
type toolset struct {
	ToolPorts
	kit           *tools.Kit
	chat          runs.Conversations
	callers       runs.Callers
	writer        runs.Writer
	confirmations runs.Confirmations
	audit         assistant.Audit
	log           *slog.Logger
}

// toolsOf are the run's tools and the chain of rules each call of them
// passes; call offers those the chain lets the model see. people are the
// conversation's: a guest among them keeps the run to the channel's own
// connectors (runs.RunScope.Guests), and an assistant that is no member
// of them, which answers in a direct conversation, gets no tool that acts
// there beyond its answer (tools.ForVisitor) and shows no connector's form.
// The connectors' tools are loaded on demand: the prompt carries their
// index, and call.Tools the tools offered from the start, with find_tools,
// and either every tool the run may load as deferred, where the provider
// loads them itself (call.ToolSearch), or load_tools and call_tool
// (tools.Offered); the same in every round (Rounds.load).
func (ts *toolset) toolsOf(
	ctx context.Context, j chat.AnswerJob, run runs.Run, s assistant.Settings, call runs.Call, people runs.Roster,
) (runs.Call, runs.Chain, map[string]tools.Tool, error) {
	asker, keyed, err := runs.AskerOf(ctx, ts.callers, j)
	if err != nil {
		return call, nil, nil, err
	}
	// A part an admin switched off offers none of its tools to a new run.
	sandboxes := ts.on(assistant.SwitchSandboxes)
	if !ts.on(assistant.SwitchWebSearch) {
		s.Web = false
	}
	chain, err := ts.Hooks.Chain(ctx, runs.HookScopeOf(j))
	if err != nil {
		return call, nil, nil, err
	}
	set := ts.kit.Builtins(j)
	maps.Copy(set, ts.workTools(j))
	call = ts.kit.WithLater(ctx, j, call, set)
	tr := tools.ToolRun{
		RunID: run.ID, AssistantID: run.AssistantID, RequestedBy: run.RequestedBy,
		ChannelID: run.ChannelID, Trigger: run.Trigger, Payer: run.Payer,
		Follow: ts.kit.Follower(j, chain), Show: ts.kit.Shower(j), Asker: asker, Reads: people.Member,
		Audit: ts.audit, Chain: chain, Tools: set,
	}
	if !people.Member(j.AssistantID) {
		// A form's answer would wake a run that reads past the ask.
		tr.Show = nil
	}
	call, cards := tools.WithSkills(ctx, ts.Skills, ts.proposing(j), answerSkillScopes(j, run), tr, call)
	call, conns := tools.WithConnectors(ctx, ts.Connectors, connectorScope(j, s, people), tr, call)
	// The modules' tools (Drive) are optional: an answer goes on without
	// them when they cannot be listed, as without a connector that fails,
	// and tells what it misses.
	var modules module.ToolOffer
	var modulesErr error
	if tools.PlaceOf(j.Asked) != "" {
		if modules, err = tools.WithModuleTools(ctx, ts.ModuleTools, tr); err != nil {
			ts.log.LogAttrs(ctx, slog.LevelWarn, "list the modules' assistant tools", slog.String("run", run.ID.String()), slog.Any("error", err))
			modulesErr = err
		}
	}
	if sandboxes {
		call = ts.kit.WithScripts(j, call, chain, cards, set)
		call = ts.kit.WithBrowser(j, s, call, chain, set)
	}
	call = ts.kit.WithWorkspace(j, s, call, chain, set)
	if sandboxes {
		call = ts.kit.WithRun(j, s, call, chain, set)
	}
	call = ts.kit.WithWeb(j, s, call, chain, set)
	searching.WithSearch(ctx, ts.kit, ts.Questions, j, run, searcher(j, asker, keyed), asker.Allows, set)
	ts.withHandbook(ctx, j, asker, keyed, set)
	tools.ForAsker(asker, set)
	visitor := !people.Member(j.AssistantID)
	if visitor {
		tools.ForVisitor(set, j)
	}
	if slices.ContainsFunc(modules.Tools, func(t module.AssistantTool) bool { _, ok := set[t.Name]; return ok && t.OwnData() }) {
		call.System += tools.ModuleToolRules
	}
	index := tools.Index{Modules: modules.Missing, Groups: modules.Groups, Connectors: conns, ModulesErr: modulesErr, Visitor: visitor}
	return ts.offered(ctx, j, run, call, chain, set, index), chain, set, nil
}

// offered is call with the run's tools: those that load the others, by
// whether the provider loads deferred tools itself (call.ToolSearch), the
// index of its connectors in the system prompt, and the tools it offers.
func (ts *toolset) offered(
	ctx context.Context, j chat.AnswerJob, run runs.Run, call runs.Call,
	chain runs.Chain, set map[string]tools.Tool, index tools.Index,
) runs.Call {
	call.ToolSearch = ts.writer.ToolSearch(call.Provider, call.Model)
	tools.WithLoading(chain, j.Asked, set, call.ToolSearch)
	index.LogConnectors(ctx, ts.log, run.ID)
	call.System += index.Note(chain, j.Asked, set)
	call.Tools = tools.Offered(chain, j.Asked, set, call.ToolSearch)
	return call
}

// connectorScope is the scope a run's connectors serve: its hooks' scope,
// how deep in a chain of agents it is, whether a guest reads along, and
// the connectors its assistant's owner lets it use.
func connectorScope(j chat.AnswerJob, s assistant.Settings, people runs.Roster) runs.RunScope {
	scope := runs.HookScopeOf(j)
	scope.AgentDepth, scope.Guests = j.AgentDepth, people.Guests()
	scope.Limited, scope.Connectors = s.Connectors.Limited, s.Connectors.Connectors
	return scope
}

// mentioning is how the run's text mentions people (runs.Roster.Mentions):
// members of the conversation, unless the person asked with an API key
// that may not write in chat. A mention notifies, as a message they
// posted would, so a key that could not post one makes the assistant
// notify nobody; nor does a key that can no longer be rebuilt.
func (a *Answerer) mentioning(ctx context.Context, j chat.AnswerJob, people runs.Roster) func(string) string {
	asker, _, err := runs.AskerOf(ctx, a.turn.Callers, j)
	notify := err == nil && asker.Allows(identity.ScopeChatWrite)
	return func(text string) string { return people.Mentions(text, notify) }
}

// withHandbook offers search_handbook as the person who asked: through
// their key when they asked with one, else as their account is now, so the
// administration pages follow their role. An account that is gone gets
// none.
func (ts *toolset) withHandbook(ctx context.Context, j chat.AnswerJob, asker identity.Principal, keyed bool, set map[string]tools.Tool) {
	if !keyed {
		if ts.callers == nil {
			return
		}
		var err error
		if asker, err = ts.callers.PrincipalOf(ctx, j.RequestedBy, uuid.UUID{}); err != nil {
			return
		}
	}
	searching.WithHandbook(ts.Handbook, asker, set)
}

// proposing is where j's run proposes skills: only a run a person asked
// for, as what an observer or an event rule read nobody asked it to learn
// from; nil for any other.
func (ts *toolset) proposing(j chat.AnswerJob) runs.SkillProposals {
	if tools.PlaceOf(j.Asked) == "" || j.Asked.Unasked() {
		return nil
	}
	return ts.kit.SkillProposals
}

// searcher is who an answer's workspace search and its citations read as:
// the assistant, held to the channels of a key limited to them that asked
// (ADR 0009), so the key reaches through the assistant no channel it
// does not reach itself.
func searcher(j chat.AnswerJob, asker identity.Principal, keyed bool) identity.Principal {
	p := identity.Principal{UserID: j.AssistantID, Role: identity.RoleMember}
	if keyed {
		p.Channels = asker.Channels
	}
	return p
}

// on says whether an admin left part of the outside work on.
func (ts *toolset) on(part string) bool { return ts.On == nil || ts.On(part) }
