// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The part kinds of this release: a new channel, an assistant, its
// membership in the chosen channels, a data set, a channel's or the
// applier's own workflow, a skill bound to the assistant and a document.
const (
	KindChannel    = "channel"
	KindAgent      = "agent"
	KindMembership = "membership"
	KindDataSet    = "dataset"
	KindWorkflow   = "workflow"
	KindSkill      = "skill"
	KindDocument   = "document"
)

// partFields are each kind's fields, required and optional, and the slot
// of each that takes a parameter; a workflow part's definition and a
// skill's files are walked by their own structure.
var partFields = map[string]struct {
	required, optional []string
	slots              map[string]slot
}{
	KindChannel: {
		required: []string{"channelKind", "name"}, optional: []string{"as", "topic", "labels", "members", "guests"},
		slots: map[string]slot{"channelKind": {accepts: []Type{TypeChoice}, values: channelKinds}, "name": textSlot, "topic": textSlot, "labels": textSlot},
	},
	KindAgent: {
		required: []string{"displayName"}, optional: []string{"as", "instructions"},
		slots: map[string]slot{"displayName": textSlot, "instructions": textSlot},
	},
	KindMembership: {required: []string{"channelId"}, slots: map[string]slot{"channelId": places}},
	KindWorkflow: {
		required: []string{"scope", "name", "definition"}, optional: []string{"channelId"},
		slots: map[string]slot{"channelId": places, "name": namingSlot},
	},
	KindSkill: {required: []string{"files"}},
	KindDataSet: {
		required: []string{"channelId", "name", "columns"}, optional: []string{"as", "keyColumn"},
		slots: map[string]slot{"channelId": place, "name": textSlot},
	},
	KindDocument: {
		required: []string{"channelId", "markdown"}, optional: []string{"title", "section"},
		slots: map[string]slot{"channelId": place, "title": textSlot, "markdown": markdownSlot},
	},
}

var partKinds = []string{KindChannel, KindAgent, KindMembership, KindDataSet, KindWorkflow, KindSkill, KindDocument}

// maxSkillFiles is as many files as a skill holds.
const maxSkillFiles = 200

// parts checks the parts: their kinds and fields and the references in
// them. A definition names exactly one assistant.
func (c *checker) parts(v any, present bool, params []Parameter) []map[string]any {
	items, ok := v.([]any)
	params = slices.Concat(params, c.partNames(items, params))
	if present && (!ok || len(items) < 1 || len(items) > MaxParts) {
		c.add("/parts", workflows.CodeList, workflows.Params{"min": 1, "max": MaxParts})
	}
	assistants := 0
	var out []map[string]any
	for i, item := range items {
		path := itemPath("/parts", i)
		m, ok := item.(map[string]any)
		if !ok {
			c.add(path, workflows.CodeNeeded, nil)
			continue
		}
		if m["kind"] == KindAgent {
			assistants++
		}
		c.part(path, m)
		walkPart(path, m, c.cat, c.reference(perChannel(params, m)))
		out = append(out, m)
	}
	if present && assistants != 1 {
		c.add("/parts", CodeAgentPart, nil)
	}
	return out
}

// part checks a part's kind, its fields and what only its kind has.
func (c *checker) part(path string, m map[string]any) {
	kind, _ := m["kind"].(string)
	spec, known := partFields[kind]
	if !known {
		c.add(path+"/kind", workflows.CodeOneOf, workflows.Params{"values": strings.Join(partKinds, ", ")})
		return
	}
	c.fields(path, m, "a "+kind+" part", append([]string{"kind"}, spec.required...), spec.optional)
	switch kind {
	case KindChannel:
		c.channel(path, m)
	case KindWorkflow:
		c.scope(path, m)
	case KindSkill:
		c.files(path+"/files", m["files"])
	case KindDataSet:
		c.dataSet(path, m)
	case KindDocument:
		c.document(path, m)
	}
}

// scope checks a workflow part's: a channel's, in channelId, or the
// applier's own, whose steps name their places and which has a channelId
// only to be made once per channel of a parameter.
func (c *checker) scope(path string, m map[string]any) {
	switch s := m["scope"]; {
	case s == string(workflows.ScopeChannel):
		if !has(m, "channelId") {
			c.add(path+"/channelId", workflows.CodeNeeded, nil)
		}
	case has(m, "scope") && s != string(workflows.ScopePerson):
		c.add(path+"/scope", workflows.CodeScope, nil)
	}
}

// files checks a skill part's files for their form; the skill format is
// its owner's (CheckParts).
func (c *checker) files(path string, v any) {
	c.list(path, v, maxSkillFiles, func(path string, v any) {
		m, ok := v.(map[string]any)
		if !ok {
			c.add(path, workflows.CodeNeeded, nil)
			return
		}
		c.fields(path, m, "a skill's file", []string{"path", "content"}, nil)
		for _, name := range []string{"path", "content"} {
			if _, isText := m[name].(string); has(m, name) && !isText {
				c.add(path+"/"+name, workflows.CodeText, workflows.Params{"max": MaxBytes})
			}
		}
	})
}

// walkPart walks a part: its fields in their slots, a workflow's
// definition by the catalog and a skill's files, whose content is text.
func walkPart(path string, part map[string]any, cat Catalog, f visit) map[string]any {
	kind, _ := part["kind"].(string)
	out := make(map[string]any, len(part))
	for name, v := range part {
		p := path + "/" + name
		switch {
		case kind == KindChannel:
			out[name] = walkChannel(p, name, v, f)
		case kind == KindWorkflow && name == "definition":
			out[name] = walkWorkflow(p, v, cat, f)
		case kind == KindSkill && name == "files":
			out[name] = walkObjects(p, v, "content", f)
		default:
			out[name] = walkAny(p, v, partFields[kind].slots[name], f)
		}
	}
	return out
}
