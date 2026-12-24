// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proposing

import (
	"maps"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// The tools' names.
const (
	ProposeTool = "propose_workflow"
	KindsTool   = "workflow_kinds"
)

// group is the tools' group, as the run's index names it.
const group = "workflows"

// format is how a definition is written, for a model that has not seen one.
const format = "A definition is {\"trigger\": {\"kind\": ...}, \"steps\": [{\"id\": \"a\", \"kind\": ...}, ...]}: one trigger, then the steps in order, " +
	"each with an id unique in the definition and its kind's fields beside them. " +
	"A later step uses what came before as {{trigger.<result>}} or {{steps.<id>.<result>}} in its texts. " +
	"A field that names a place, a person or an agent takes their plain id, never a name or <#id>, or a reference to a result of that type. "

// definitionSchema is the input's definition: its shape here, the kinds'
// fields by their catalog, which the workflows module checks.
var definitionSchema = map[string]any{
	"type": "object", "required": []string{"trigger", "steps"}, "additionalProperties": false,
	"properties": map[string]any{
		"trigger": map[string]any{
			"type": "object", "required": []string{"kind"}, "description": "What starts it",
			"properties": map[string]any{"kind": map[string]any{"type": "string", "enum": names(definition.Triggers)}},
		},
		"steps": map[string]any{
			"type": "array", "minItems": 1, "maxItems": definition.MaxSteps, "description": "What it does, in order",
			"items": map[string]any{
				"type": "object", "required": []string{"id", "kind"},
				"properties": map[string]any{
					"id":   map[string]any{"type": "string"},
					"kind": map[string]any{"type": "string", "enum": names(definition.Steps)},
				},
			},
		},
	},
}

func names(kinds []definition.Kind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.Name
	}
	return out
}

func properties(channel string) map[string]any {
	return map[string]any{
		"name": map[string]any{"type": "string", "minLength": 1, "maxLength": workflows.MaxNameLen, "description": "What the person calls it"},
		"scope": map[string]any{
			"type": "string", "enum": []string{string(workflows.ScopeChannel), string(workflows.ScopePerson)},
			"description": "channel: it belongs to that channel, whose owners alone may create one; " +
				"person: the person's own, which acts as them and must name the place of its trigger and of every step that acts in one",
		},
		channel:      map[string]any{"type": "string", "description": "The channel's id, with scope channel and only then"},
		"definition": definitionSchema,
	}
}

var propose = module.AssistantTool{
	Name: ProposeTool,
	Description: "Propose a workflow to the person who asked you: it is stored as a draft that only they see and that runs nothing, " +
		"until they check it and enable it themselves. Use it when they ask for something that happens on its own, by a time or an event. " +
		"Read the fields of the kinds you use with " + KindsTool + " first. " + format +
		"Answers the draft's link, which you give to the person, or everything that is wrong with it, each with its path: correct that and call it again. " +
		"You cannot enable, start or change it afterwards.",
	Schema: map[string]any{
		"type": "object", "properties": properties("channel"), "required": []string{"name", "scope", "definition"}, "additionalProperties": false,
	},
	Needs: identity.ScopeWorkflowWrite, Writes: true, Drafts: true, ChannelInputs: []string{"channel"}, Group: group,
}

var kinds = module.AssistantTool{
	Name: KindsTool,
	Description: "The kinds of trigger and step a workflow is made of, for " + ProposeTool + ": without kinds the name of each, " +
		"with them their fields and results as JSON Schema. Also the ids a definition may need: this conversation's, yours, the person's, " +
		"and the connectors this channel's workflows may use, in your direct conversation with the person also those of their own.",
	Schema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kinds": map[string]any{
				"type": "array", "maxItems": maxKinds, "items": map[string]any{"type": "string", "enum": append(names(definition.Triggers), names(definition.Steps)...)},
				"description": "The kinds to describe in full",
			},
		},
		"additionalProperties": false,
	},
	// Nothing it answers is anyone's text or data; Drafts, as its sibling
	// alone uses it.
	Needs: identity.ScopeWorkflowRead, Drafts: true, Group: group,
}

// ForClient is propose_workflow for an MCP client, which creates the draft
// for the person whose key it uses: it names the channel as the
// operation does and reads the kinds with the API's operation.
func ForClient() module.AssistantTool {
	t := propose
	t.Description = "Propose a workflow to the person whose key you use: it is stored as a draft that only they see and that runs nothing, " +
		"until they check it in the web app and enable it. " + format +
		"The operation listWorkflowKinds (call_api) gives every kind's fields and results; 422 lists everything that is wrong, each with its path."
	t.Schema = maps.Clone(propose.Schema)
	t.Schema["properties"] = properties("channelId")
	t.ChannelInputs = []string{"channelId"}
	return t
}
