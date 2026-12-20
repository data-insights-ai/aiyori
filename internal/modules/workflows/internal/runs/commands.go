// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// A command trigger as a slash command (docs/explanation/workflows.md, "Triggers"): the
// composer's menu in a channel lists the commands of its enabled
// workflows, and typing one starts a run as startWorkflowRun does.

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// textHint is the menu's hint for a workflow that reads the command's
// text; one that reads none takes no argument.
const textHint = "[text]"

// Commands are a channel's command workflows as slash commands
// (module.Provides.SlashCommands): its own, then the workspace workflows
// its labels bring, each with its command once, the first's. The
// integrations module asks them after the built-in, the registered and
// the other modules' commands, whose names a workflow may not take (the
// problems commandBuiltin and commandTaken).
type Commands struct{ s *Service }

var _ module.SlashCommands = Commands{}

// Commands is the service's slash command source.
func (s *Service) Commands() Commands { return Commands{s} }

// Commands implements module.SlashCommands: the commands of the enabled
// workflows the caller reads in the channel, each described by the
// workflow's name.
func (c Commands) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	ws, err := c.commanding(ctx, at)
	if err != nil {
		return nil, err
	}
	var out []module.SlashCommand
	for _, w := range ws {
		name := w.Command()
		if !w.Acts() || slices.ContainsFunc(out, func(o module.SlashCommand) bool { return o.Name == name }) {
			continue
		}
		hint := ""
		if definition.UsesText(w.Definition) {
			hint = textHint
		}
		out = append(out, module.SlashCommand{Name: name, Description: w.Name, ArgumentHint: hint, Source: module.SlashWorkflow})
	}
	return out, nil
}

// Names implements module.SlashCommands: the commands of the enabled
// workspace workflows, which admins manage and an integration registered
// later may not take. A channel's workflow reserves no name: its owner
// may not hold one against the workspace's admins, nor may their refusal
// tell of a channel they do not read. An integration registered under its
// command runs there instead, which the workflow then says
// (CommandShadowed). A workflow's own command gives way to every other
// source's at save and enabling (the problem commandTaken).
func (c Commands) Names(ctx context.Context) ([]string, error) {
	return c.s.p.Store.WorkspaceCommandNames(ctx)
}

// Run implements module.SlashCommands: the channel's first enabled
// workflow with the command starts a run by the caller, the text after
// the name as its input. One only disabled or paused here is refused as
// startWorkflowRun refuses it; a name none has is another source's.
func (c Commands) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	ws, err := c.commanding(ctx, at)
	if err != nil {
		return module.SlashResult{}, false, err
	}
	ws = slices.DeleteFunc(ws, func(w workflows.Workflow) bool { return w.Command() != run.Name })
	if len(ws) == 0 {
		return module.SlashResult{}, false, nil
	}
	w := ws[0]
	if i := slices.IndexFunc(ws, workflows.Workflow.Acts); i >= 0 {
		w = ws[i]
	}
	// Starting it is startWorkflowRun's: a key needs its scope, and acts
	// in the workflows' area, as that operation would.
	p, err := identity.PrincipalFrom(ctx)
	if err == nil {
		p, err = p.Doing(identity.ScopeWorkflowWrite)
	}
	if err != nil {
		return module.SlashResult{}, true, fmt.Errorf("%w: %w", workflows.ErrForbidden, err)
	}
	d, err := c.s.StartIn(identity.WithPrincipal(ctx, p), w.ID, at.Channel.ID, run.Arguments)
	if err != nil {
		return module.SlashResult{}, true, err
	}
	return module.SlashResult{Visibility: module.SlashPublic, WorkflowRunID: d.ID}, true, nil
}

// commanding are the workflows with a command the caller reads in the
// channel, as listWorkflows lists them: none for a key without its scope
// (workflow:read), and none where nothing runs: an archived channel, and
// a direct or encrypted one, which is never a place.
func (c Commands) commanding(ctx context.Context, at module.SlashContext) ([]workflows.Workflow, error) {
	ch := at.Channel
	if ch.Archived() || ch.Encrypted || ch.Kind == chat.KindDirect || !at.Caller.Allows(identity.ScopeWorkflowRead) {
		return nil, nil
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	ws, err := c.s.p.Definitions.List(identity.WithPrincipal(ctx, p.ForOperation(identity.ScopeWorkflowRead)), ch.ID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil, nil
	}
	return slices.DeleteFunc(ws, func(w workflows.Workflow) bool { return w.Command() == "" }), err
}
