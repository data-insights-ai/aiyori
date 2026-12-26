// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"slices"
	"unicode/utf8"
)

// The triggers that fire on what people do together in a place: it went
// quiet, they answered a form, a poll closed (docs/explanation/workflows.md,
// "Triggers").

// The defaults and bounds of a quiet trigger.
const (
	DefaultQuietMinutes   = 10
	DefaultMinMessages    = 5
	DefaultMaxWaitMinutes = 120
	// MaxMinMessages bounds minMessages: the engine keeps that many ids of
	// the messages it counts.
	MaxMinMessages = 100
)

// The bounds of a standing form: chat's longest label, and few enough
// questions to answer in a message.
const (
	maxFormQuestions = 10
	maxFormLabel     = 80
)

// quietTrigger fires once a place was quiet for quietMinutes after
// minMessages new messages of people, at the latest maxWaitMinutes after
// the first of them.
var quietTrigger = Kind{Name: "quiet", Fields: []Field{
	placeField,
	{Name: "quietMinutes", Type: FieldNumber, Min: 1, Max: MaxIntervalMinutes, Doc: "fire once nobody wrote for N minutes; 10 when absent"},
	{Name: "minMessages", Type: FieldNumber, Min: 1, Max: MaxMinMessages, Doc: "after at least N new messages of people; 5 when absent"},
	{Name: "maxWaitMinutes", Type: FieldNumber, Min: 1, Max: 10080,
		Doc: "fire at the latest N minutes after the first of them, also while people go on writing; 120 when absent, at least quietMinutes"},
}, Results: map[string]ValueType{"message": ValueMessage, "first": ValueMessage, "place": ValuePlace}, check: checkQuiet}

// formTrigger fires on each answer to the form the workflow keeps in its
// place, and on each press of a button its post steps posted. What people
// typed is a text under values., never a target.
var formTrigger = Kind{Name: "form", Fields: []Field{
	placeField,
	{Name: "text", Type: FieldText, Required: true, Max: 2000, Doc: "what the form says, in Markdown; the workflow posts it once it is enabled"},
	{Name: "buttons", Type: FieldLabels, Required: true, Max: 5, Doc: "the buttons that send the form, 1 to 5 labels; each person answers once"},
	{Name: "questions", Type: FieldFields, Max: maxFormQuestions,
		Doc: "the form's text fields: a name, read as trigger.values.<name>, and its label; shown in the order of their names"},
}, Results: map[string]ValueType{"person": ValuePerson, "place": ValuePlace, "message": ValueMessage, "action": ValueChoice},
	Open: []string{"values."}, check: checkForm}

// pollTrigger fires once a poll in a place closed, whoever posted it.
var pollTrigger = Kind{Name: "poll", Fields: []Field{placeField}, Results: map[string]ValueType{
	"message": ValueMessage, "place": ValuePlace, "author": ValuePerson, "text": ValueText, "options": ValueText, "counts": ValueText,
	"voters": ValueNumber, "winner": ValueChoice, "tie": ValueYesNo,
}}

// tellKind writes to the person who started the run alone. It is a kind
// of its own and no field of post: a release that does not know it fails
// the step instead of posting the text in the channel. It gives later
// steps nothing, as they read messages as the owner.
var tellKind = Kind{Name: "tell", Fields: []Field{
	{Name: "text", Type: FieldText, Required: true, Max: 4000,
		Doc: "the message, in Markdown, to the person who typed the command or answered the form, alone"},
}, check: func(n node, c *checker) {
	switch {
	case c.triggerKind != "command" && c.triggerKind != "form":
		c.add(n.path+"/kind", CodeStarterTrigger, nil)
	case c.everywhere && !c.answered:
		// Only a post answers the request: without one its caller is told
		// that the command failed although the message arrives.
		c.add(n.path+"/kind", CodeAfterAnswer, nil)
	}
}}

// checkQuiet holds the latest start at or after the quiet one, which
// could never come otherwise.
func checkQuiet(n node, c *checker) {
	quiet, latest := NumberOr(n.fields, "quietMinutes", DefaultQuietMinutes), NumberOr(n.fields, "maxWaitMinutes", DefaultMaxWaitMinutes)
	if latest < quiet {
		c.add(n.path+"/maxWaitMinutes", CodeMaxWait, Params{"quiet": quiet})
	}
}

// NumberOr is a number field's value, or its default when absent.
func NumberOr(fields map[string]any, name string, absent int) int {
	if v, ok := fields[name].(float64); ok {
		return int(v)
	}
	return absent
}

// checkForm holds the buttons apart, whose labels are what a run reads,
// and the questions to labels chat shows.
func checkForm(n node, c *checker) {
	checkButtons(n, c)
	questions, _ := n.fields["questions"].(map[string]any)
	for name, v := range questions {
		if label, _ := v.(string); utf8.RuneCountInString(label) > maxFormLabel {
			c.add(n.path+"/questions/"+name, CodePlainText, Params{"max": maxFormLabel})
		}
	}
}

// checkButtons refuses the same label twice: the label pressed is the
// value a later step compares.
func checkButtons(n node, c *checker) {
	labels, _ := n.fields["buttons"].([]any)
	for i, l := range labels {
		if _, isText := l.(string); isText && slices.Contains(labels[:i], l) {
			c.add(itemPath(n.path+"/buttons", i), CodeSameOption, nil)
		}
	}
}

// checkPostButtons allows a post's own buttons only under its own text: a
// webhook's message brings its own, and an answer to a command may be
// shown to the caller alone, where nobody presses.
func checkPostButtons(n node, c *checker) {
	if _, has := n.fields["buttons"]; !has {
		return
	}
	answer, _ := n.fields["answer"].(bool)
	if answer || n.fields["message"] == "webhook" {
		c.add(n.path+"/buttons", CodeButtonsWithText, nil)
		return
	}
	checkButtons(n, c)
	c.pressable[c.stepAt] = true
}
