// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// A workflow's command and the slash commands beside it. The menu lists
// a name once, from its first source: the built-in, the integrations',
// the other modules', then the workflows' (a channel's own before those
// its labels bring). A command that would never run is refused at save;
// one a channel's own workflow takes over in some channels later, as a
// label comes on, the admins' overview shows (CommandTakenIn).

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const commandPath = "/definition/trigger/command"

// otherCommand refuses a command another source has: a built-in's
// (commandBuiltin) or another module's or integration's (commandTaken),
// wherever that source lists it.
func (s *Service) otherCommand(ctx context.Context, def []byte) ([]Problem, error) {
	name := definition.CommandOf(def)
	if name == "" {
		return nil, nil
	}
	if module.IsSlashBuiltin(name) {
		return []Problem{problem(commandPath, definition.CodeCommandBuiltin, definition.Params{"command": name})}, nil
	}
	if s.p.OtherCommands == nil {
		return nil, nil
	}
	others, err := s.p.OtherCommands(ctx)
	if err != nil || !slices.Contains(others, name) {
		return nil, err
	}
	return []Problem{problem(commandPath, definition.CodeCommandTaken, definition.Params{"command": name})}, nil
}

// clash refuses w's command while another source has it (otherCommand)
// or another enabled workflow of its place does: another of its channel,
// or for a workspace workflow another workspace workflow, whose labels
// may meet on a channel. A command that works everywhere (a copied slash
// command) meets every place: a channel's workflow beside it would never
// run, its arguments going to the other's service. A disabled w
// clashes with none until it is enabled, which checks it again; its own
// earlier version does not count.
func (s *Service) clash(ctx context.Context, w Workflow) error {
	name := w.Command()
	if name == "" || !w.Enabled {
		return nil
	}
	// Another source may have taken it while w was disabled.
	taken, err := s.otherCommand(ctx, w.Definition)
	if err != nil {
		return err
	}
	if len(taken) > 0 {
		return &Invalid{Problems: taken}
	}
	others, err := s.p.Store.Commanded(ctx, name)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(others, func(o Workflow) bool {
		if o.ID == w.ID {
			return false
		}
		if everywhere(o) || everywhere(w) {
			return true
		}
		return o.Workspace() == w.Workspace() && (w.Workspace() || o.ChannelID == w.ChannelID)
	}) {
		return nil
	}
	return &Invalid{Problems: []Problem{problem(commandPath, definition.CodeCommandTaken, definition.Params{"command": name})}}
}

// takenIn sets each workspace workflow's CommandTakenIn, for the admins'
// overview: only channels the admin reads and that are not end-to-end
// encrypted count, as the overview keeps chat's privacy and would
// otherwise tell of a workflow in a private channel.
func (s *Service) takenIn(ctx context.Context, ws []Workflow, seen map[uuid.UUID]*chat.ChannelView) error {
	for i := range ws {
		if !ws[i].Workspace() || ws[i].Command() == "" || s.p.Workspaces == nil {
			continue
		}
		taken, err := s.p.Workspaces.TakenIn(ctx, ws[i])
		if err != nil {
			return err
		}
		n := 0
		for _, id := range taken {
			c, err := s.readable(ctx, seen, id)
			if err != nil {
				return err
			}
			if c != nil && !c.Encrypted {
				n++
			}
		}
		ws[i].CommandTakenIn = n
	}
	return nil
}

// shadowed sets CommandShadowed on each workflow whose command another
// source has now: an admin may register an integration under a channel's
// workflow's command, which reserves none (runs.Commands.Names), and the
// menu then runs the integration's there.
func (s *Service) shadowed(ctx context.Context, ws []Workflow) error {
	if s.p.OtherCommands == nil || !slices.ContainsFunc(ws, func(w Workflow) bool { return w.Command() != "" }) {
		return nil
	}
	others, err := s.p.OtherCommands(ctx)
	if err != nil {
		return err
	}
	for i := range ws {
		if name := ws[i].Command(); name != "" && slices.Contains(others, name) {
			ws[i].CommandShadowed = true
		}
	}
	return nil
}

// everywhere reports whether w's command works in every channel.
func everywhere(w Workflow) bool {
	on, _ := definition.EverywhereOf(w.Definition)
	return on && w.Workspace()
}
