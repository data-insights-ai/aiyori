// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// equip offers a command's run its tools, by what it was asked, and tells
// the model its connectors and what it misses (tools.Index). A revision whose context
// needs a module's tools the person no longer has (the calendar
// disconnected, the key without its scope) is noAccess: it would answer
// from nothing.
func (w *CommandWorker) equip(
	ctx context.Context, p *prepared, r runs.Run, req assistant.CommandRequest, principal identity.Principal, scope runs.RunScope,
) (string, error) {
	p.tools = map[string]tools.Tool{}
	var mt moduleTools
	var missing tools.Index
	tr := tools.ToolRun{
		RunID: r.ID, AssistantID: r.AssistantID, RequestedBy: r.RequestedBy, ChannelID: r.ChannelID,
		Trigger: runs.TriggerCommand, Payer: runs.PayerPersonal, Asker: principal,
		Audit: w.audit, Chain: p.chain, Tools: p.tools,
	}
	if usesModuleTools(req.Name) {
		// The modules' tools its assistant may use, as an answer's, under
		// the grant the api wrote as it started the command (begin).
		var err error
		if mt, err = w.commandTools(ctx, req.Draft.Context, tr, p); err != nil {
			return "", err
		}
		missing.Modules, missing.Groups, missing.ModulesErr = mt.added.Missing, mt.added.Groups, mt.err
	}
	switch name := req.Name; {
	case name == assistant.TranslateCommand, name == assistant.DraftCommand:
		// A translation only translates; a revision reads no more than
		// its modules' tools.
	case name != "decisions":
		scopes := runs.SkillScopes{AssistantID: scope.AssistantID, PersonID: scope.PersonID}
		p.call, _ = tools.WithSkills(ctx, w.skills, w.proposals, scopes, tr, p.call)
		p.call, missing.Connectors = tools.WithConnectors(ctx, w.conns, scope, tr, p.call)
		if name == "ask" && w.search != nil {
			// /ask answers from the rest of the workspace too, as only its
			// caller may read it, and paid as the command.
			p.tools[tools.SearchTool] = searching.Searching{
				Search: w.search, Questions: w.asks, People: w.people, As: principal,
				Bill: embeddings.Question{PersonID: r.RequestedBy, AssistantID: r.AssistantID, ChannelID: r.ChannelID, Trigger: runs.TriggerCommand},
			}.Tool()
		}
		if name == "ask" && w.handbook != nil {
			p.tools[tools.HandbookTool] = searching.HandbookFor(w.handbook, principal)
		}
	case w.memory != nil:
		// /decisions proposes and does nothing else: no skill or connector.
		p.tools[tools.ProposeTool] = w.proposing(principal, r)
	}
	tools.ForAsker(principal, p.tools)
	if problem := moduleToolsKept(mt, p); problem != "" {
		return problem, nil
	}
	p.call.ToolSearch = w.writer.ToolSearch(p.call.Provider, p.call.Model)
	tools.WithLoading(p.chain, "", p.tools, p.call.ToolSearch)
	missing.LogConnectors(ctx, w.log, r.ID)
	p.call.System += missing.Note(p.chain, "", p.tools)
	p.call.Tools = tools.Offered(p.chain, "", p.tools, p.call.ToolSearch)
	return "", nil
}

// usesModuleTools says a command is offered the modules' tools, as an
// answer is: every one but a translation, which only translates, and
// /decisions, which only proposes.
func usesModuleTools(name string) bool {
	return name != assistant.TranslateCommand && name != "decisions"
}

// moduleTools are the modules' tools a command was offered, and per
// context besides the conversation (the calendar) the names of its
// group, which the revision needs.
type moduleTools struct {
	added  module.ToolOffer
	needed map[assistant.DraftContext][]string
	// err is why none could be listed, where the assistant may use some.
	err error
}

// commandTools offers a command the modules' tools the person has, as
// an answer is: they act as the person on their own connection,
// under their rules (p.chain), and only the person reads the answer, so
// none waits for a confirmation. A command goes on without them when
// they cannot be listed, and tells what it misses; a revision, which
// needs those of its contexts, fails and runs again, unless the api
// refused the run, which ends it as noAccess (moduleToolsKept).
func (w *CommandWorker) commandTools(ctx context.Context, contexts []assistant.DraftContext, run tools.ToolRun, p *prepared) (moduleTools, error) {
	added, err := tools.WithModuleTools(ctx, w.modules, run)
	if err != nil && !errors.Is(err, tools.ErrNotGranted) && readsBeyondConversation(contexts) {
		return moduleTools{}, err
	}
	if err != nil {
		w.log.LogAttrs(ctx, slog.LevelWarn, "list the modules' assistant tools", slog.String("run", run.RunID.String()), slog.Any("error", err))
	}
	out := moduleTools{added: added, needed: map[assistant.DraftContext][]string{}, err: err}
	for _, c := range contexts {
		if c == assistant.DraftConversation {
			continue
		}
		out.needed[c] = []string{}
		for _, t := range added.Tools {
			if t.Group == string(c) {
				out.needed[c] = append(out.needed[c], t.Name)
			}
		}
	}
	return out, nil
}

// moduleToolsKept checks that each context a revision names keeps a tool
// after ForAsker (noAccess otherwise) and offers those tools from the first
// round, as the revision reads its contexts with them for certain; it
// adds their rule to the call once any module tool is kept.
func moduleToolsKept(m moduleTools, p *prepared) string {
	kept := func(n string) bool { _, ok := p.tools[n]; return ok }
	for _, names := range m.needed {
		if !slices.ContainsFunc(names, kept) {
			return string(chat.ProblemNoAccess)
		}
		for _, n := range names {
			if t, ok := p.tools[n]; ok {
				t.Loaded = true
				p.tools[n] = t
			}
		}
	}
	if slices.ContainsFunc(m.added.Tools, func(t module.AssistantTool) bool { return kept(t.Name) }) {
		p.call.System += tools.ModuleToolRules
	}
	return ""
}

// readsBeyondConversation reports whether a revision needs a context
// other than its conversation, which only the modules' tools read.
func readsBeyondConversation(contexts []assistant.DraftContext) bool {
	return slices.ContainsFunc(contexts, func(c assistant.DraftContext) bool { return c != assistant.DraftConversation })
}
