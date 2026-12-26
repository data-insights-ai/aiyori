// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import "strings"

// ValueType is the type of a value a trigger or step gives later steps.
type ValueType string

// The value types (docs/explanation/workflows.md, "Data between steps"). A place, a person, a
// message and an entry the engine produces are ids; only they may fill a
// field that names a target.
const (
	ValueText    ValueType = "text"
	ValueNumber  ValueType = "number"
	ValueYesNo   ValueType = "yesNo"
	ValueTime    ValueType = "time"
	ValuePerson  ValueType = "person"
	ValuePlace   ValueType = "place"
	ValueMessage ValueType = "message"
	ValueEntry   ValueType = "entry"
	ValueChoice  ValueType = "choice"
	// ValueDocument is a document's id.
	ValueDocument ValueType = "document"
)

// Kind is a trigger or step kind: its fields, the values it gives later
// steps, and the rules across its fields that one field alone cannot say.
type Kind struct {
	Name    string
	Fields  []Field
	Results map[string]ValueType
	// ResultValues are the values a choice result takes, when the kind
	// fixes them (an ask's labels are the definition's own).
	ResultValues map[string][]string
	// Open are the prefixes of the results whose names come from outside
	// (open.go): a text each.
	Open  []string
	check func(n node, c *checker)
}

// The steps' shared fields: what happens when a step fails (docs/explanation/workflows.md,
// "Steps run in order").
var failureFields = []Field{
	{Name: "onFailure", Type: FieldChoice, Values: []string{"stop", "continue", "recover"},
		Doc: "stop the run (the default), go on with the next step, or run the steps under recover"},
	{Name: "recover", Type: FieldSteps, Doc: "the steps that run when this one failed, with onFailure recover"},
}

// placeField names the place a trigger listens in or a step acts in; the
// workflow's own channel when absent.
var placeField = Field{Name: "place", Type: FieldPlace, Doc: "a channel; the workflow's channel when absent, which a person's workflow has none of"}

// Triggers are the trigger kinds of this release (docs/explanation/workflows.md).
var Triggers = []Kind{
	{Name: "schedule", Fields: []Field{
		{Name: "times", Type: FieldTimes, Doc: "times of day, HH:MM"},
		{Name: "weekdays", Type: FieldWeekdays, Doc: "the weekdays it fires on; every day when absent"},
		{Name: "dayOfMonth", Type: FieldNumber, Min: 1, Max: 31, Doc: "the day of the month it fires on, instead of weekdays"},
		{Name: "timeZone", Type: FieldTimeZone, Doc: "an IANA time zone, needed with times"},
		{Name: "everyMinutes", Type: FieldNumber, Min: 1, Max: MaxIntervalMinutes,
			Doc: "fire every N minutes instead of at times, at least the policy's shortest interval"},
	}, Results: map[string]ValueType{"time": ValueTime}, check: checkSchedule},
	{Name: "message", Fields: []Field{
		placeField,
		{Name: "words", Type: FieldWords, Doc: "whole words, any of which the message must contain"},
		{Name: "pattern", Type: FieldPattern, Doc: "an RE2 pattern the message must match"},
		{Name: "senderId", Type: FieldPerson, Doc: "only this person's messages"},
		{Name: "withFile", Type: FieldBoolean, Doc: "only messages with a file"},
		{Name: "outsideThreads", Type: FieldBoolean, Doc: "only messages outside a thread: no reply fires it"},
		{Name: "withoutAgents", Type: FieldBoolean, Doc: "only messages that mention no agent: one that does is left to that agent"},
	}, Results: map[string]ValueType{"message": ValueMessage, "author": ValuePerson, "place": ValuePlace, "text": ValueText}},
	{Name: "member", Fields: []Field{placeField},
		Results: map[string]ValueType{"member": ValuePerson, "place": ValuePlace}},
	// A command fires only in the workflow's own channel: its trigger.place is
	// that channel, never where else a person typed it, so a run starts only
	// where the owner's rights were checked when the version was written, and
	// a key limited to channels that may start it reaches every place.
	{Name: "command", Fields: []Field{
		{Name: "command", Type: FieldCommand, Doc: "a slash command that starts it in the workflow's channel, without the slash"},
		{Name: "label", Type: FieldText, Max: 80, Doc: "the label of the web app's button"},
		{Name: "everywhere", Type: FieldBoolean,
			Doc: "a workspace workflow's command works in every channel and direct conversation the caller may post in, " +
				"as a registered command did; each run belongs to where it was typed"},
		{Name: "visibility", Type: FieldChoice, Values: []string{"public", "private"},
			Doc: "with everywhere: who sees the answer, the channel (the default) or the caller alone; sent in the call's event"},
		{Name: "argumentHint", Type: FieldText, Max: 100,
			Doc: "with everywhere: what the command takes, shown after it in the composer's menu; [text] when absent"},
	}, Results: map[string]ValueType{"person": ValuePerson, "place": ValuePlace, "text": ValueText}, check: checkCommand},
	// A webhook trigger fires on a POST to the workflow's own URL with its
	// token (integrations keeps both). The body is its value as text, each
	// field of its top level one more under body.; none ever names a target.
	// A display name is no target: only a channel's workflow, which posts
	// as its own account, shows the message under it, that account
	// beside it; a person's posts as them, under their name alone.
	{Name: "webhook", Fields: []Field{
		{Name: "overrides", Type: FieldBoolean, Only: "channel",
			Doc: "a post of the webhook's message shows it under the display name and emoji its body names " +
				"(username, icon_emoji), as an incoming webhook that allowed it did"},
	}, Results: map[string]ValueType{"body": ValueText}, Open: []string{"body."}},
	// An entry of a place's record (memory's channel-entries.changed), or
	// one overdue (the round): once per entry and change, and per due time;
	// or a document of the place, once per version kept (document.saved).
	{Name: "recordChanged", Fields: []Field{
		placeField,
		{Name: "change", Type: FieldChoice, Required: true, Values: entryChanges,
			Doc: "written (proposed or in effect), changed (text, owner, due date, reopened), confirmed by a person, done, " +
				"overdue: still open overdueMinutes after its time, or documentUpdated: a document of the place got an update"},
		{Name: "entryKind", Type: FieldChoice, Values: []string{"decision", "question", "actionItem"},
			Doc: "only entries of this kind; any when absent; not with documentUpdated"},
		{Name: "overdueMinutes", Type: FieldNumber, Min: 0, Max: 43200,
			Doc: "with overdue: minutes past an action item's due date, or after a question took effect; only entries that name a person"},
	}, Results: map[string]ValueType{
		"entry": ValueEntry, "message": ValueMessage, "place": ValuePlace, "text": ValueText, "owner": ValuePerson,
		"entryKind": ValueChoice, "inEffect": ValueYesNo, "due": ValueTime, "document": ValueDocument,
	}, ResultValues: map[string][]string{"entryKind": {"decision", "question", "actionItem"}}, check: checkRecordChanged},
	quietTrigger,
	formTrigger,
	pollTrigger,
}

// entryChanges are what a recordChanged trigger fires on.
var entryChanges = []string{"written", "changed", "confirmed", "done", "overdue", "documentUpdated"}

// Steps are the step kinds of this release.
var Steps = []Kind{
	{Name: "agent", Fields: []Field{
		{Name: "agentId", Type: FieldAgent, Required: true, Doc: "the agent that answers, one that runs in Aiyori"},
		placeField,
		{Name: "instruction", Type: FieldText, Required: true, Max: 4000, Doc: "what the assistant is to do; the only text that instructs it"},
		{Name: "reads", Type: FieldPlace, Only: "person",
			Doc: "a channel the agent reads beside its place: its newest messages, as the workflow's person may read them " +
				"when the step runs; only a person's own workflow, as a recurring task read one"},
		threadField,
	}, Results: map[string]ValueType{"message": ValueMessage, "text": ValueText}},
	{Name: "post", Fields: []Field{
		placeField,
		{Name: "text", Type: FieldText, Max: 4000, Doc: "the message, in Markdown; needed unless message is webhook"},
		{Name: "message", Type: FieldChoice, Values: []string{"text", "webhook"},
			Doc: "text: the step's text (the default); webhook: the message a webhook trigger's body describes, as an incoming webhook takes it"},
		{Name: "buttons", Type: FieldLabels, Max: 5,
			Doc: "with text: buttons below it, 1 to 5 labels; the first press closes them, fires the workflow's form trigger and ends a repeat step that waits for it"},
		{Name: "actionUrl", Type: FieldURL, Doc: "where the answers to the webhook message's buttons and form go, signed as a call sends"},
		{Name: "answer", Type: FieldBoolean,
			Doc: "answers the command in the request, where it was typed: as the workflow's account in the caller's thread, " +
				"or to the caller alone for a private command, an empty text or a direct conversation; " +
				"only with a command that works everywhere, at the top after nothing but calls"},
		threadField,
	}, Results: map[string]ValueType{"message": ValueMessage}, check: checkPost},
	tellKind,
	{Name: "ask", Fields: []Field{
		placeField,
		{Name: "people", Type: FieldPeople, Required: true, Max: MaxAnswerers, Doc: "who is asked"},
		{Name: "question", Type: FieldText, Required: true, Max: 2000},
		{Name: "actions", Type: FieldLabels, Required: true, Max: 5, Doc: "the buttons, 1 to 5 labels"},
		{Name: "mode", Type: FieldChoice, Values: []string{"first", "all"}, Doc: "go on at the first answer (the default) or at everyone's"},
		{Name: "remindMinutes", Type: FieldNumber, Min: 15, Max: 10080, Doc: "remind who has not answered after N minutes"},
		{Name: "deadlineMinutes", Type: FieldNumber, Min: 5, Max: 43200, Doc: "stop waiting after N minutes; 7 days when absent"},
	}, Results: map[string]ValueType{"answeredBy": ValuePerson, "action": ValueChoice, "timedOut": ValueYesNo}},
	// A poll asks the channel (docs/explanation/documents-and-polls.md, "In a workflow"): its question is
	// the message's text, its ballot always open, as chat's polls are.
	{Name: "poll", Fields: []Field{
		placeField,
		{Name: "question", Type: FieldText, Required: true, Max: 2000, Doc: "the question, in Markdown"},
		{Name: "options", Type: FieldLabels, Required: true, Min: 2, Max: MaxPollOptions, Doc: "the options, 2 to 20 labels, each once"},
		{Name: "multiple", Type: FieldBoolean, Doc: "people choose several options; one when absent"},
		{Name: "votes", Type: FieldChoice, Values: []string{"changeable", "final"},
			Doc: "a vote may change until the poll closes (the default), or is final"},
		{Name: "remindMinutes", Type: FieldNumber, Min: 15, Max: 43199, Doc: "remind who has not voted after N minutes, before the deadline"},
		{Name: "deadlineMinutes", Type: FieldNumber, Min: 5, Max: 43200, Doc: "close the poll after N minutes; 7 days when absent"},
		threadField,
	}, Results: map[string]ValueType{
		"message": ValueMessage, "options": ValueText, "counts": ValueText, "voters": ValueNumber, "winner": ValueChoice, "tie": ValueYesNo,
		"deleted": ValueYesNo,
	}, check: checkPoll},
	{Name: "wait", Fields: []Field{
		{Name: "minutes", Type: FieldNumber, Min: 1, Max: 43200, Doc: "wait N minutes"},
		{Name: "until", Type: FieldTimeOfDay, Doc: "wait until the next HH:MM, instead of minutes"},
		{Name: "timeZone", Type: FieldTimeZone, Doc: "the time zone of until"},
	}, check: checkWait},
	{Name: "condition", Fields: []Field{
		{Name: "match", Type: FieldChoice, Values: []string{"all", "any"}, Doc: "all comparisons must hold (the default), or any"},
		{Name: "comparisons", Type: FieldComparisons, Required: true, Max: 10},
		{Name: "then", Type: FieldSteps, Required: true},
		{Name: "otherwise", Type: FieldSteps},
	}},
	parallelKind,
	repeatKind,
	startKind,
	connectorKind,
	{Name: "record", Fields: []Field{
		placeField,
		{Name: "entryKind", Type: FieldChoice, Required: true, Values: []string{"decision", "question", "actionItem"}},
		{Name: "text", Type: FieldText, Required: true, Max: 2000},
		{Name: "ownerId", Type: FieldPerson, Doc: "who an action item or question is for"},
		{Name: "wait", Type: FieldBoolean, Doc: "wait until a person accepts or rejects the proposal; an entry in effect does not wait"},
		{Name: "deadlineMinutes", Type: FieldNumber, Min: 5, Max: 43200, Doc: "with wait, stop waiting after N minutes; 7 days when absent"},
	}, Results: map[string]ValueType{
		"entry": ValueEntry, "message": ValueMessage, "inEffect": ValueYesNo, "decision": ValueChoice, "timedOut": ValueYesNo,
	}, ResultValues: map[string][]string{"decision": {"accepted", "rejected"}}, check: checkEntry},
	// A dataset step fills a data set of the place it belongs to, from the
	// values of the trigger and the steps before it (docs/explanation/data-sets.md).
	{Name: "dataset", Fields: []Field{
		{Name: "dataSet", Type: FieldDataSet, Required: true,
			Doc: "the data set, by its id; whoever may read it then sees what the step writes"},
		{Name: "rows", Type: FieldText, Max: maxReference,
			Doc: "one {{reference}} to a JSON list of objects, a row each, whose fields the cells name as {{row.<field>}}; one row when absent"},
		{Name: "cells", Type: FieldCells, Required: true, Max: maxColumns,
			Doc: "the value of each column, by its name, a text; a number and a time are read from it"},
	}, Results: map[string]ValueType{"rows": ValueNumber}, check: checkDataSet},
	documentKind,
	// A call sends a signed request to the URL the step names, through
	// integrations (its secrets, egress guard and delivery log), and waits
	// for its delivery without a process.
	{Name: "call", Fields: []Field{
		{Name: "url", Type: FieldURL, Required: true, Doc: "the URL, written here; https, or http to a host admins listed as internal"},
		{Name: "body", Type: FieldChoice, Values: []string{"fields", "event"},
			Doc: "fields: a JSON object of the fields below (the default); event: the trigger's message or command as outgoing webhooks and slash commands send it"},
		{Name: "fields", Type: FieldFields, Max: 50, Doc: "the body's fields, each a text"},
	}, Results: map[string]ValueType{"status": ValueNumber, "answer": ValueText, "reply": ValueText}, Open: []string{"answer."}, check: checkCall},
	{Name: "remind", Fields: []Field{
		{Name: "personId", Type: FieldPerson, Required: true},
		{Name: "text", Type: FieldText, Required: true, Max: 500},
		{Name: "inMinutes", Type: FieldNumber, Min: 0, Max: 525600, Doc: "when, from the step on; at once when absent"},
	}},
}

// threadField says where a step's message goes.
var threadField = Field{Name: "thread", Type: FieldChoice, Values: []string{"none", "trigger", "beside", "run"},
	Doc: "none: in the place; trigger: in the thread of the trigger's message; " +
		"beside: where the trigger's message is, in its thread or at the top; run: in one thread of this run (the default)"}

// The fixed bounds of this release, which protect the server whatever the
// operator configures. The policy's limits (docs/explanation/workflows.md, "Limits") on
// steps and intervals are checked against a definition by the module
// (Checked.Steps, Checked.Intervals): MaxSteps bounds their ceiling, and a
// schedule fires at least daily.
const (
	MaxSteps           = 1000
	MaxDepth           = 4
	MaxIntervalMinutes = 1440
	MaxAnswerers       = 50
	// MaxPollOptions is chat's most options of a poll
	// (identity.MaxPollOptions); a workspace that allows fewer refuses the
	// post, which fails the step.
	MaxPollOptions = 20
	// defaultDeadlineMinutes is a waiting step's deadline when it names
	// none: 7 days.
	defaultDeadlineMinutes = 7 * 24 * 60
)

func kindOf(kinds []Kind, name string) (Kind, bool) {
	for _, k := range kinds {
		if k.Name == name {
			return k, true
		}
	}
	return Kind{}, false
}

// checkSchedule allows times (on weekdays or a day of the month) or an
// interval, and needs a time zone with times; it records the shortest
// interval for the policy.
func checkSchedule(n node, c *checker) {
	_, times := n.fields["times"]
	_, every := n.fields["everyMinutes"]
	_, weekdays := n.fields["weekdays"]
	_, day := n.fields["dayOfMonth"]
	_, zone := n.fields["timeZone"]
	switch {
	case times == every:
		c.add(n.path, CodeTimesOrInterval, nil)
	case every && (weekdays || day || zone):
		c.add(n.path+"/everyMinutes", CodeIntervalAlone, nil)
	case times && !zone:
		c.add(n.path+"/timeZone", CodeZoneWithTimes, nil)
	case weekdays && day:
		c.add(n.path+"/dayOfMonth", CodeWeekdaysOrDay, nil)
	}
	// Only valid times are compared: any other item is a problem of its
	// field already, and an object or a list cannot be compared at all.
	items, _ := n.fields["times"].([]any)
	seen := map[string]bool{}
	for i, it := range items {
		s, ok := it.(string)
		if !ok || !timeOfDay.MatchString(s) {
			continue
		}
		if seen[s] {
			c.add(itemPath(n.path+"/times", i), CodeSameTime, nil)
		}
		seen[s] = true
	}
	if iv, ok := scheduleInterval(n); ok {
		c.out.Intervals = append(c.out.Intervals, iv)
	}
}

// checkEntry allows a deadline only on a record step that waits: one that
// does not would never reach it, and its writer would think it does.
func checkEntry(n node, c *checker) {
	_, deadline := n.fields["deadlineMinutes"]
	if waits, _ := n.fields["wait"].(bool); deadline && !waits {
		c.add(n.path+"/deadlineMinutes", CodeDeadlineWithWait, nil)
	}
}

// checkPoll holds a poll's options to chat's rules (each once, as chat
// trims them; how many is the field's list bound) and its reminder before
// its deadline, which chat refuses otherwise: the run would fail only
// when it posts.
func checkPoll(n node, c *checker) {
	options, _ := n.fields["options"].([]any)
	seen := map[string]bool{}
	for i, o := range options {
		s, ok := o.(string)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		switch {
		case seen[s]:
			c.add(itemPath(n.path+"/options", i), CodeSameOption, nil)
		case strings.Contains(s, ","):
			// The results list the options and their counts as text, a
			// comma between two: a comma in a label would split it.
			c.add(itemPath(n.path+"/options", i), CodeOptionComma, nil)
		}
		seen[s] = true
	}
	remind, ok := n.fields["remindMinutes"].(float64)
	if !ok {
		return
	}
	deadline, ok := n.fields["deadlineMinutes"].(float64)
	if !ok {
		deadline = defaultDeadlineMinutes
	}
	if remind >= deadline {
		c.add(n.path+"/remindMinutes", CodeRemindBeforeDeadline, Params{"deadline": int(deadline)})
	}
}

// checkWait allows minutes or a time of day with its zone.
func checkWait(n node, c *checker) {
	_, minutes := n.fields["minutes"]
	_, until := n.fields["until"]
	_, zone := n.fields["timeZone"]
	switch {
	case minutes == until:
		c.add(n.path, CodeMinutesOrUntil, nil)
	case until != zone:
		c.add(n.path+"/timeZone", CodeZoneWithUntil, nil)
	}
}

// checkRecordChanged needs overdueMinutes with change overdue, and only
// there, keeps decisions, which are never open, out of it, and takes no
// kind of entry for a document.
func checkRecordChanged(n node, c *checker) {
	_, minutes := n.fields["overdueMinutes"]
	overdue := n.fields["change"] == "overdue"
	switch {
	case overdue && !minutes:
		c.add(n.path+"/overdueMinutes", CodeNeeded, nil)
	case minutes && !overdue:
		c.add(n.path+"/overdueMinutes", CodeOverdueMinutes, nil)
	}
	if overdue && n.fields["entryKind"] == "decision" {
		c.add(n.path+"/entryKind", CodeOneOf, Params{"values": "question, actionItem"})
	}
	if _, kind := n.fields["entryKind"]; kind && n.fields["change"] == "documentUpdated" {
		c.add(n.path+"/entryKind", CodeUnknownField, nil)
	}
}
