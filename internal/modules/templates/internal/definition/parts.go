// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The part kinds of this release: a new channel, an assistant, its
// membership in the chosen channels, a channel's workflow and a skill
// bound to the assistant. The document part follows (ticket TPL-12).
const (
	KindChannel    = "channel"
	KindAgent      = "agent"
	KindMembership = "membership"
	KindWorkflow   = "workflow"
	KindSkill      = "skill"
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
		required: []string{"displayName"}, optional: []string{"instructions"},
		slots: map[string]slot{"displayName": textSlot, "instructions": textSlot},
	},
	KindMembership: {required: []string{"channelId"}, slots: map[string]slot{"channelId": places}},
	KindWorkflow: {
		required: []string{"scope", "channelId", "name", "definition"},
		slots:    map[string]slot{"channelId": places, "name": textSlot},
	},
	KindSkill: {required: []string{"files"}},
}

var partKinds = []string{KindChannel, KindAgent, KindMembership, KindWorkflow, KindSkill}

// maxSkillFiles is as many files as a skill holds.
const maxSkillFiles = 200

// parts checks the parts: their kinds and fields and the references in
// them. A definition names exactly one assistant.
func (c *checker) parts(v any, present bool, params []Parameter) []map[string]any {
	items, ok := v.([]any)
	ref := c.reference(slices.Concat(params, c.channelNames(items, params)))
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
		walkPart(path, m, c.cat, ref)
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
		if s, has := m["scope"]; has && s != string(workflows.ScopeChannel) {
			c.add(path+"/scope", workflows.CodeScope, nil)
		}
	case KindSkill:
		c.files(path+"/files", m["files"])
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
