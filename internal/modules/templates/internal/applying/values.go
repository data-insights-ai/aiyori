// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// What is wrong with a request's values and its assistant before any part
// is rendered.

import (
	"uuid"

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
		v := values[p.Name]
		items, list := v.([]any)
		if !list {
			items = []any{v}
		}
		for _, item := range items {
			if _, example := item.(map[string]any); example {
				out = append(out, workflows.NewProblem("/values/"+p.Name, workflows.CodeExampleValue, workflows.Params{"type": typ}))
				break
			}
		}
	}
	return out
}
