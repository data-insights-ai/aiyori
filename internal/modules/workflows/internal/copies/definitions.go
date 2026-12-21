// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies

import (
	"encoding/json/v2"
	"regexp"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// The definitions of ADR 0037's table, "Integrations, event rules and
// recurring tasks become workflows": each does what its source did, in
// the catalog's kinds.

type object = map[string]any

// definition is the JSON of a trigger and its steps.
func definition(trigger object, steps ...object) []byte {
	raw, err := json.Marshal(object{"trigger": trigger, "steps": steps}, json.Deterministic(true))
	if err != nil {
		panic("copies: a definition of maps and strings: " + err.Error())
	}
	return raw
}

// incoming: the webhook's body is the message it posts as before, the
// answers to its buttons and form go to its action URL.
func incoming(i integrations.Integration) []byte {
	post := object{"id": "post", "kind": "post", "message": "webhook", "thread": "none"}
	if i.URL != "" {
		post["actionUrl"] = i.URL
	}
	trigger := object{"kind": "webhook"}
	if i.Overrides {
		trigger["overrides"] = true
	}
	return definition(trigger, post)
}

// outgoing: a message that starts with one of its trigger words (any
// without) is sent in today's payload, and the answer's markdown, else
// its text, is posted in the message's thread.
func outgoing(i integrations.Integration) []byte {
	trigger := object{"kind": "message"}
	if len(i.TriggerWords) > 0 {
		trigger["pattern"] = firstWord(i.TriggerWords)
	}
	answer := func(field string) object {
		return object{"id": "post" + field, "kind": "post", "text": "{{steps.call.answer." + field + "}}", "thread": "beside"}
	}
	// A text is filled when it sorts after a blank one (a comparison trims
	// both sides): the catalog has no "not empty", and an empty answer
	// posts nothing, as the outgoing webhook posted none.
	filled := func(field string) []object {
		return []object{{"value": "{{steps.call.answer." + field + "}}", "op": "greater", "operand": " "}}
	}
	return definition(trigger,
		object{"id": "call", "kind": "call", "url": i.URL, "body": "event"},
		object{
			"id": "markdown", "kind": "condition", "comparisons": filled("markdown"), "then": []object{answer("markdown")},
			"otherwise": []object{{"id": "text", "kind": "condition", "comparisons": filled("text"), "then": []object{answer("text")}}},
		},
	)
}

// firstWord is the pattern of an outgoing webhook's trigger words as it
// matched them (integrations.Triggers): the message's first word, in any
// case and without the punctuation after it, is one of them.
func firstWord(words []string) string {
	quoted := make([]string, len(words))
	for n, w := range words {
		quoted[n] = regexp.QuoteMeta(strings.ToLower(w))
	}
	return `(?i)^\s*(?:` + strings.Join(quoted, "|") + `)\pP*(?:\s|$)`
}

// rule: a message, file or member rule asks its agent with its
// instruction, a message's in its thread; a question or action item
// rule reminds the entry's owner once it is overdue.
func rule(r module.CopiedRule) []byte {
	switch r.Kind {
	case "question", "actionItem":
		return definition(
			object{"kind": "recordChanged", "change": "overdue", "entryKind": r.Kind, "overdueMinutes": r.AfterMinutes},
			object{"id": "remind", "kind": "remind", "personId": "{{trigger.owner}}", "text": "{{trigger.text}}"},
		)
	case "member":
		return definition(object{"kind": "member"}, agent(r, "none"))
	}
	trigger := object{"kind": "message"}
	if r.Kind == "file" {
		trigger["withFile"] = true
	}
	if len(r.Words) > 0 && r.Kind == "message" {
		trigger["words"] = r.Words
	}
	if r.Pattern != "" && r.Kind == "message" {
		trigger["pattern"] = r.Pattern
	}
	if r.SenderID != zero {
		trigger["senderId"] = r.SenderID.String()
	}
	return definition(trigger, agent(r, "trigger"))
}

func agent(r module.CopiedRule, thread string) object {
	return object{"id": "agent", "kind": "agent", "agentId": r.AgentID.String(), "instruction": r.Instruction, "thread": thread}
}

// weekdays are the schedule's names of the days, from Sunday as Go's.
var weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// TaskDefinition: at its time of day in its zone, daily, on weekdays or weekly on
// its next run's weekday, its agent answers in the person's direct
// conversation with it (dm).
func TaskDefinition(t module.CopiedTask, dm string) []byte {
	zone := t.TimeZone
	loc, err := time.LoadLocation(zone)
	if zone == "" || err != nil {
		zone, loc = "UTC", time.UTC
	}
	at := t.RunAt.In(loc)
	trigger := object{"kind": "schedule", "times": []string{at.Format("15:04")}, "timeZone": zone}
	switch t.Repeat {
	case "weekdays":
		trigger["weekdays"] = weekdays[1:6]
	case "weekly":
		trigger["weekdays"] = []string{weekdays[at.Weekday()]}
	}
	step := object{"id": "agent", "kind": "agent", "agentId": t.AgentID.String(), "instruction": t.Instruction, "thread": "none"}
	if dm != "" {
		step["place"] = dm
	}
	if t.ChannelID != (uuid.UUID{}) {
		step["reads"] = t.ChannelID.String()
	}
	return definition(trigger, step)
}

// commandDefinition: the command, the same name, works in every channel
// and calls with today's payload, and the reply answers it there or the
// caller alone, as the command answered.
func commandDefinition(i integrations.Integration) []byte {
	trigger := object{"kind": "command", "command": i.Name, "everywhere": true}
	if i.Visibility == module.SlashPrivate {
		trigger["visibility"] = "private"
	}
	if hint := strings.TrimSpace(i.ArgumentHint); hint != "" {
		trigger["argumentHint"] = hint // its menu hint, as it showed
	}
	return definition(trigger,
		object{"id": "call", "kind": "call", "url": i.URL, "body": "event"},
		object{"id": "answer", "kind": "post", "text": "{{steps.call.reply}}", "answer": true},
	)
}
