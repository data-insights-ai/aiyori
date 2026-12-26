// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// A request's values and its assistant before any part is rendered: what
// is wrong with them, and the names of the channels they are.

import (
	"context"
	"maps"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// choiceProblems are what is wrong with the assistant's choice: an
// existing one, or owner, provider and model of a new one.
func choiceProblems(c Choice) []templates.Problem {
	existing := c.ID != (uuid.UUID{})
	described := c.Owner != "" || c.Provider != "" || c.Model != ""
	complete := c.Owner != "" && c.Provider != "" && c.Model != ""
	if existing && !described || !existing && complete {
		return nil
	}
	return []templates.Problem{workflows.NewProblem("/agent", workflows.CodeOneOf,
		workflows.Params{"values": "agentId, or owner, provider and model"})}
}

// valueProblems refuse an example where a channel or a person goes: a
// template is applied to ids of the workspace.
func valueProblems(d definition.Definition, values map[string]any) []templates.Problem {
	var out []templates.Problem
	for _, p := range d.Parameters {
		var typ string
		switch p.Type {
		case definition.TypeChannel, definition.TypeChannels:
			typ = "place"
		case definition.TypePerson, definition.TypePeople:
			typ = "person"
		default:
			continue
		}
		for _, item := range itemsOf(values[p.Name]) {
			if _, example := item.(map[string]any); example {
				out = append(out, workflows.NewProblem("/values/"+p.Name, workflows.CodeExampleValue, workflows.Params{"type": typ}))
				break
			}
		}
	}
	return out
}

// itemsOf are the items of a list, or a value alone.
func itemsOf(v any) []any {
	if items, list := v.([]any); list {
		return items
	}
	return []any{v}
}

// readChannels notes the names of the channels pl's values are, for the
// texts that name them (definition.Known), and which are encrypted. One the
// caller does not read, also with a key that reads no channel, has none:
// the part that needs it is refused by its own operation.
func (s *Service) readChannels(ctx context.Context, pl *plan) error {
	cctx, refused := as(ctx, identity.ScopeChatRead)
	if refused != nil {
		return nil
	}
	for _, p := range pl.def.Parameters {
		if p.Type != definition.TypeChannel && p.Type != definition.TypeChannels {
			continue
		}
		for _, item := range itemsOf(pl.values[p.Name]) {
			text, _ := item.(string)
			id, err := uuid.Parse(text)
			if err != nil {
				continue // rendering says so
			}
			c, err := s.p.Chat.Channel(cctx, id)
			if chat.Unreadable(err) {
				continue
			}
			if err != nil {
				return err
			}
			pl.known.Channels[id], pl.sealed[id] = c.Name, c.Encrypted
		}
	}
	return nil
}

// canonical is values with every id a parameter of d is spelled one way,
// so that what is rendered and stored names an account as identity does.
func canonical(d definition.Definition, values map[string]any) map[string]any {
	out := maps.Clone(values)
	for _, p := range d.Parameters {
		switch p.Type {
		case definition.TypeChannel, definition.TypeChannels, definition.TypePerson, definition.TypePeople:
			if v, given := out[p.Name]; given {
				out[p.Name] = canonicalID(v)
			}
		}
	}
	return out
}

func canonicalID(v any) any {
	switch x := v.(type) {
	case string:
		if id, err := uuid.Parse(x); err == nil {
			return id.String()
		}
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = canonicalID(item)
		}
		return out
	}
	return v
}
