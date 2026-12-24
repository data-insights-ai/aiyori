// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// A channel part: a new channel other parts may name as their place
// (names.go).

import (
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// channelKinds are the kinds of channel a part creates.
var channelKinds = []string{string(chat.KindPublic), string(chat.KindPrivate)}

const (
	// maxMembers is how many entries a channel part's members have, a
	// people parameter being one parameter's targets.
	maxMembers = 30
	maxLabels  = 20
)

// channel checks a channel part's fields for their form; its name and
// topic are chat's to check once rendered (CheckParts).
func (c *checker) channel(path string, m map[string]any) {
	if s, isText := m["channelKind"].(string); has(m, "channelKind") && !strings.Contains(s, "{{") {
		if !isText {
			c.add(path+"/channelKind", workflows.CodeOneOf, workflows.Params{"values": strings.Join(channelKinds, ", ")})
		} else {
			c.oneOf(path+"/channelKind", s, channelKinds)
		}
	}
	for _, name := range []string{"name", "topic"} {
		if _, isText := m[name].(string); has(m, name) && !isText {
			c.add(path+"/"+name, workflows.CodeText, workflows.Params{"max": MaxBytes})
		}
	}
	if items, isList := m["labels"].([]any); isList {
		c.list(path+"/labels", items, maxLabels, func(path string, v any) {
			if _, isText := v.(string); !isText {
				c.add(path, workflows.CodeText, workflows.Params{"max": MaxBytes})
			}
		})
	}
	if items, isList := m["members"].([]any); isList {
		c.list(path+"/members", items, maxMembers, func(string, any) {})
	}
}

// walkChannel walks a field of a channel part. Members are a people
// parameter or a list of person parameters, guests an addresses
// parameter, labels a words parameter or a list of texts: no person and
// no address of a workspace goes into a template.
func walkChannel(path, name string, v any, f visit) any {
	_, list := v.([]any)
	whole := func(t Type) slot { return slot{accepts: []Type{t}, target: true, whole: true} }
	switch {
	case name == "members" && list:
		return walkItems(path, v, whole(TypePerson), f)
	case name == "members":
		return f(path, whole(TypePeople), v)
	case name == "guests":
		return f(path, whole(TypeAddresses), v)
	case name == "labels" && !list:
		return f(path, whole(TypeWords), v)
	}
	return walkAny(path, v, partFields[KindChannel].slots[name], f)
}

func walkItems(path string, v any, s slot, f visit) any {
	items, _ := v.([]any)
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = f(itemPath(path, i), s, item)
	}
	return out
}

// channelProblems are what chat refuses of a channel's name and topic.
func channelProblems(path string, fields map[string]any) []Problem {
	var out []Problem
	name, _ := fields["name"].(string)
	if _, err := chat.NormalizeChannelName(name); err != nil {
		out = append(out, refused(path+"/name", "chat", err))
	}
	topic, _ := fields["topic"].(string)
	if _, err := chat.NormalizeTopic(topic); err != nil {
		out = append(out, refused(path+"/topic", "chat", err))
	}
	return out
}
