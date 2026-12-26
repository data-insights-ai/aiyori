// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Code names what is wrong with a field, so a client says it in its own
// language with the problem's params; Message says it in English for the
// API and MCP. A client that does not know a code shows the message.
type Code string

// Params are the values a problem's text names, by name: a bound, a
// reference, a type.
type Params = map[string]any

// The codes of a definition's problems, the module's (a request's name,
// scope and channel, the workspace's policy and the places it names) and
// the policy's own. Each has its English text, with its params between
// braces.
const (
	CodeNeeded       Code = "needed"
	CodeUnknownField Code = "unknownField"
	CodeText         Code = "text"
	CodePlainText    Code = "plainText"
	CodeBoolean      Code = "boolean"
	CodeNumber       Code = "number"
	CodeOneOf        Code = "oneOf"
	CodeTimeOfDay    Code = "timeOfDay"
	CodeCommand      Code = "command"
	// CodeCommandBuiltin: a command name a built-in slash command has,
	// which the composer's menu would list and run instead.
	CodeCommandBuiltin Code = "commandBuiltin"
	// CodeCommandTaken: a command name another source's command has, or
	// another enabled workflow's in the same place, which the menu would
	// list and run instead.
	CodeCommandTaken     Code = "commandTaken"
	CodeTimeZone         Code = "timeZone"
	CodePatternLength    Code = "patternLength"
	CodePatternInvalid   Code = "patternInvalid"
	CodeList             Code = "list"
	CodeComparison       Code = "comparison"
	CodeOperandWithEmpty Code = "operandWithEmpty"
	CodeReference        Code = "reference"
	CodeUnknownReference Code = "unknownReference"
	CodeTargetReference  Code = "targetReference"
	CodeTargetValue      Code = "targetValue"
	CodeTargetID         Code = "targetId"
	CodeExample          Code = "example"
	CodeTooLarge         Code = "tooLarge"
	CodeDefinition       Code = "definition"
	CodeTooManySteps     Code = "tooManySteps"
	CodeNode             Code = "node"
	CodeTriggerKind      Code = "triggerKind"
	CodeStepKind         Code = "stepKind"
	CodeSteps            Code = "steps"
	CodeBranch           Code = "branch"
	CodeJoinN            Code = "joinN"
	CodeTooDeep          Code = "tooDeep"
	CodeStepID           Code = "stepId"
	CodeDuplicateID      Code = "duplicateId"
	CodeRecover          Code = "recover"
	CodeTimesOrInterval  Code = "timesOrInterval"
	CodeIntervalAlone    Code = "intervalAlone"
	CodeZoneWithTimes    Code = "zoneWithTimes"
	CodeWeekdaysOrDay    Code = "weekdaysOrDay"
	CodeSameTime         Code = "sameTime"
	CodeDeadlineWithWait Code = "deadlineWithWait"
	CodeSameOption       Code = "sameOption"
	CodeOptionComma      Code = "optionComma"
	// CodeRemindBeforeDeadline: a reminder at or after the deadline, given
	// in minutes (7 days when the step names none).
	CodeRemindBeforeDeadline Code = "remindBeforeDeadline"
	CodeMinutesOrUntil       Code = "minutesOrUntil"
	CodeZoneWithUntil        Code = "zoneWithUntil"
	// CodeOverdueMinutes: overdueMinutes of a recordChanged trigger that
	// does not fire on overdue entries.
	CodeOverdueMinutes Code = "overdueMinutes"
	// CodeMaxWait: a quiet trigger's latest start before its quiet one.
	CodeMaxWait Code = "maxWait"
	// CodePressable: untilPressed names a message without buttons.
	CodePressable       Code = "pressable"
	CodeButtonsWithText Code = "buttonsWithText"
	// CodeStarterTrigger: a step for the person who started the run where
	// no person does.
	CodeStarterTrigger Code = "starterTrigger"
	// CodeAfterAnswer: a step for the person who typed a command that works
	// everywhere, with no post before it that answers them.
	CodeAfterAnswer Code = "afterAnswer"
	// CodeWorkflow: a workflow to start that the writer may not start, or
	// whose trigger is no command.
	CodeWorkflow Code = "workflow"
	// CodeConnector: a connector the workflow may not use where it runs;
	// CodeTool: a tool the connector does not have.
	CodeConnector Code = "connector"
	CodeTool      Code = "tool"
	// CodeStartsItself: a workflow that starts itself, directly or around.
	CodeStartsItself      Code = "startsItself"
	CodeScope             Code = "scope"
	CodeName              Code = "name"
	CodeChannel           Code = "channel"
	CodeLabel             Code = "label"
	CodeScopeField        Code = "scopeField"
	CodeWorkspacePlace    Code = "workspacePlace"
	CodePersonPlace       Code = "personPlace"
	CodePersonCommand     Code = "personCommand"
	CodeAutonomy          Code = "autonomy"
	CodeExampleValue      Code = "exampleValue"
	CodeCreators          Code = "creators"
	CodeLimitCeiling      Code = "limitCeiling"
	CodeLimitFloor        Code = "limitFloor"
	CodeLimitWorkspace    Code = "limitWorkspace"
	CodeRetention         Code = "retention"
	CodeRetentionWithin   Code = "retentionWithin"
	CodePolicySteps       Code = "policySteps"
	CodePolicyInterval    Code = "policyInterval"
	CodePolicyBranches    Code = "policyBranches"
	CodeStepNotAllowed    Code = "stepNotAllowed"
	CodePollsNotAllowed   Code = "pollsNotAllowed"
	CodeDocsNotAllowed    Code = "documentsNotAllowed"
	CodePlaceUnreadable   Code = "placeUnreadable"
	CodePlaceEncrypted    Code = "placeEncrypted"
	CodePerson            Code = "person"
	CodeAgent             Code = "agent"
	CodeURL               Code = "url"
	CodeFields            Code = "fields"
	CodeFieldName         Code = "fieldName"
	CodeFieldsWithEvent   Code = "fieldsWithEvent"
	CodeEventTrigger      Code = "eventTrigger"
	CodeWebhookTrigger    Code = "webhookTrigger"
	CodeTextOrWebhook     Code = "textOrWebhook"
	CodeActionWithWebhook Code = "actionWithWebhook"
	// CodeEverywhereCommand: a field that goes only with a command that
	// works in every channel (everywhere).
	CodeEverywhereCommand Code = "everywhereCommand"
	// CodeAnswerFirst: a post that answers the command, which runs in the
	// request, at the top after nothing but calls.
	CodeAnswerFirst Code = "answerFirst"
	// CodeInternalHost: a host admins listed as internal, which only a
	// workflow an admin owns or a workspace workflow reaches, never a
	// person's own.
	CodeInternalHost Code = "internalHost"
	// CodeHTTPS: http to a host no admin listed.
	CodeHTTPS Code = "https"
	// CodeDataSet: a data set the writer may not fill, or in a workflow
	// that has no owner, whose rights a row keeps.
	CodeDataSet Code = "dataSet"
	// CodeDataSetCells: a column the data set does not have, or its key
	// column left out.
	CodeDataSetCells Code = "dataSetCells"
)

var texts = map[Code]string{
	CodeNeeded:               "is needed",
	CodeUnknownField:         "is no field of {of}",
	CodeText:                 "a text of 1 to {max} characters",
	CodePlainText:            "a text of 1 to {max} characters without {{",
	CodeBoolean:              "true or false",
	CodeNumber:               "a whole number from {min} to {max}",
	CodeOneOf:                "one of {values}",
	CodeTimeOfDay:            "a time of day, HH:MM",
	CodeCommand:              "a lowercase command name without the slash",
	CodeCommandBuiltin:       "/{command} is a built-in command; choose another name",
	CodeCommandTaken:         "/{command} is already another command here; choose another name",
	CodeTimeZone:             "an IANA time zone, such as Europe/Vienna",
	CodePatternLength:        "an RE2 pattern of at most {max} bytes",
	CodePatternInvalid:       "an RE2 pattern: {error}",
	CodeList:                 "a list of {min} to {max} items",
	CodeComparison:           "an object with value, op and operand",
	CodeOperandWithEmpty:     "empty compares with nothing",
	CodeReference:            "one {{reference}} to a value of the trigger or an earlier step",
	CodeUnknownReference:     "names {{{ref}}}, which the trigger or an earlier step does not give",
	CodeTargetReference:      "names {{{ref}}}, which is no {type} the engine produced",
	CodeTargetValue:          "an id or a {{reference}}",
	CodeTargetID:             "the id of a {type}, or a {{reference}} to one",
	CodeExample:              `an id, a {{reference}} or {"example": "<label>"} of 1 to {max} characters`,
	CodeTooLarge:             "at most {max} bytes",
	CodeDefinition:           "a JSON object with trigger and steps",
	CodeTooManySteps:         "at most {max} steps, nested ones included",
	CodeNode:                 "an object with a kind",
	CodeTriggerKind:          "a trigger kind of listWorkflowKinds",
	CodeStepKind:             "a step kind of listWorkflowKinds",
	CodeSteps:                "a list of at least one step",
	CodeBranch:               "an object with steps",
	CodeJoinN:                "goes with join n, and only with it, and at most the number of branches",
	CodeTooDeep:              "steps nest at most {max} levels deep",
	CodeStepID:               "a lowercase id of letters, digits and _, starting with a letter",
	CodeDuplicateID:          "{id} is the id of another step",
	CodeRecover:              "goes with onFailure recover, and only with it",
	CodeTimesOrInterval:      "either times or everyMinutes",
	CodeIntervalAlone:        "stands alone, without weekdays, dayOfMonth or timeZone",
	CodeZoneWithTimes:        "is needed with times",
	CodeWeekdaysOrDay:        "either weekdays or dayOfMonth",
	CodeSameTime:             "the same time twice",
	CodeDeadlineWithWait:     "goes with wait",
	CodeSameOption:           "the same option twice",
	CodeOptionComma:          "an option without a comma, which separates the options in the step's results",
	CodeRemindBeforeDeadline: "fewer minutes than the deadline's {deadline}",
	CodeMinutesOrUntil:       "either minutes or until",
	CodeZoneWithUntil:        "goes with until, and only with it",
	CodeOverdueMinutes:       "goes with change overdue, and only with it",
	CodeMaxWait:              "at least the {quiet} minutes of quietMinutes",
	CodePressable:            "the {{reference}} to the message of an earlier post step with buttons",
	CodeButtonsWithText:      "goes with the step's text, not a webhook's message or a command's answer",
	CodeStarterTrigger:       "goes with a command or a form as the trigger: no person starts this workflow's runs",
	CodeAfterAnswer:          "in a command that works everywhere, goes after the post that answers it",
	CodeWorkflow:             "a workflow you may start here, whose trigger is a command",
	CodeConnector:            "a connector this workflow may use here",
	CodeTool:                 "a tool the connector has",
	CodeStartsItself:         "a workflow that does not start this one again, directly or around",
	CodeScope:                "channel, workspace or person",
	CodeName:                 "a name of 1 to {max} characters",
	CodeChannel:              "a channel that is not direct or end-to-end encrypted",
	CodeLabel:                "a label of the workspace",
	CodeScopeField:           "goes with scope {scope} alone",
	CodeWorkspacePlace:       "empty or a {{reference}}: a workspace workflow acts in the channel of each run",
	CodePersonPlace:          "a channel or a {{reference}}: a person's workflow has no channel of its own",
	CodePersonCommand:        "none: a person's workflow starts from its button or startWorkflowRun, a slash command is a channel's",
	CodeAutonomy:             "act or propose",
	CodeExampleValue:         "an example value; put the id of a {type} here",
	CodeCreators:             "managers or admins",
	CodeLimitCeiling:         "{min} to {max}, the operator's ceiling",
	CodeLimitFloor:           "{min} to {max}, the operator's floor",
	CodeLimitWorkspace:       "{min} to {max}, within the workspace's",
	CodeRetention:            "0 to {max}",
	CodeRetentionWithin:      "1 to {max}, within the workspace's",
	CodePolicySteps:          "at most {max} steps, nested ones included, as the policy and the channel's limits allow",
	CodePolicyInterval:       "at least {min} minutes apart, as the policy and the channel's limits allow",
	CodePolicyBranches:       "at most {max} branches, as the policy and the channel's limits allow",
	CodeStepNotAllowed:       "a step kind the workspace's policy allows",
	CodePollsNotAllowed:      "a poll step only by someone the workspace lets post polls; here only admins do",
	CodeDocsNotAllowed:       "a step that creates a document only by someone the workspace lets create one; here only the channel's owners and admins do",
	CodePlaceUnreadable:      "a channel you read",
	CodePlaceEncrypted:       "a channel that is not end-to-end encrypted",
	CodePerson:               "a person",
	CodeAgent:                "an enabled agent, in Aiyori or outside",
	CodeURL:                  "an http or https URL of at most {max} characters, with a host, without user information and without {{",
	CodeFields:               "an object of 1 to {max} fields",
	CodeFieldName:            "a field name of letters, digits, _ and -, at most 64 characters",
	CodeFieldsWithEvent:      "goes with a body of fields, not the trigger's event",
	CodeEventTrigger:         "the trigger's event is sent only for a message or command trigger",
	CodeWebhookTrigger:       "the webhook's message is posted only with a webhook trigger",
	CodeTextOrWebhook:        "either text or the webhook's message",
	CodeActionWithWebhook:    "goes with the webhook's message, whose buttons and form it answers",
	CodeEverywhereCommand:    "goes only with a command that works in every channel",
	CodeAnswerFirst:          "answers the command only at the top, after nothing but calls",
	CodeInternalHost:         "a host admins listed as internal, which only a workflow an admin owns or a workspace workflow calls",
	CodeHTTPS:                "https; http only to a host admins listed as internal",
	CodeDataSet:              "a data set you may read and post beside, which keeps rows, in a channel's or a person's workflow",
	CodeDataSetCells:         "a value for columns the data set has, its key column among them",
}

// Codes are every code, in a fixed order: the contract's enum holds them.
func Codes() []Code { return slices.Sorted(maps.Keys(texts)) }

// NewProblem is the problem of code at path, its message the code's text
// with params put in.
func NewProblem(path string, code Code, params Params) Problem {
	msg := texts[code]
	for name, v := range params {
		msg = strings.ReplaceAll(msg, "{"+name+"}", fmt.Sprint(v))
	}
	return Problem{Path: path, Code: code, Params: params, Message: msg}
}
