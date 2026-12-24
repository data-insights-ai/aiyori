// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Problem is one thing wrong with a definition, at the JSON pointer of
// its field below the definition. Its code is a template's own (below,
// the contract's AssistantTemplateProblemCode) or, for a field's value
// and for a workflow part, a workflow's (WorkflowProblemCode).
type Problem = workflows.Problem

// A template's own codes (docs/explanation/templates.md): its definition, parameters and parts.
const (
	CodeTemplateID       workflows.Code = "templateId"
	CodeLanguages        workflows.Code = "languages"
	CodeParameterName    workflows.Code = "parameterName"
	CodeDuplicateName    workflows.Code = "duplicateName"
	CodeUnknownParameter workflows.Code = "unknownParameter"
	CodeUnusedParameter  workflows.Code = "unusedParameter"
	CodeParameterType    workflows.Code = "parameterType"
	CodeNoParameter      workflows.Code = "noParameter"
	CodeTemplateAgent    workflows.Code = "templateAgent"
	CodeAgentPart        workflows.Code = "agentPart"
	CodeAddress          workflows.Code = "address"
	CodeRefused          workflows.Code = "refused"
	CodeJoinedReference  workflows.Code = "joinedReference"
	CodeUnknownLabel     workflows.Code = "unknownLabel"
	CodeUnknownColumn    workflows.Code = "unknownColumn"
	CodeTitleOrSection   workflows.Code = "titleOrSection"
)

// texts are the codes' English texts, with their params between braces.
var texts = map[workflows.Code]string{
	CodeTemplateID:       "a lowercase id of letters, digits and single hyphens, starting with a letter, of at most {max} characters",
	CodeLanguages:        "texts in at least one of {languages}, and in no other language",
	CodeParameterName:    "a name of letters and digits, starting with a lowercase letter, of at most {max} characters",
	CodeDuplicateName:    "{name} is the name of another parameter or part",
	CodeUnknownParameter: "names {{params.{name}}}, which is no parameter of the template",
	CodeUnusedParameter:  "is used by no part",
	CodeParameterType:    "a parameter of type {types}, written {{params.<name>}} as the whole value",
	CodeNoParameter:      "takes no parameter",
	CodeTemplateAgent:    `{"example": "<label>"} of 1 to {max} characters, which the template's agent fills`,
	CodeAgentPart:        "exactly one part of kind agent",
	CodeAddress:          "an email address",
	CodeRefused:          "refused by {owner}: {error}",
	CodeJoinedReference:  "with the text around it, makes a {{reference}}; braces go into the template, not into a value",
	CodeUnknownLabel:     "{name} is no label of the workspace",
	CodeUnknownColumn:    "{name} is no column of the data set",
	CodeTitleOrSection:   "either title, for a new document, or section, of the channel's document",
}

// Codes are a template's own codes, sorted: the contract lists the same.
func Codes() []workflows.Code { return slices.Sorted(maps.Keys(texts)) }

// NewProblem is the problem of code at path, its message the code's
// English text with params put in; a workflow's code has a workflow's text.
func NewProblem(path string, code workflows.Code, params workflows.Params) Problem {
	msg, own := texts[code]
	if !own {
		return workflows.NewProblem(path, code, params)
	}
	for name, v := range params {
		msg = strings.ReplaceAll(msg, "{"+name+"}", fmt.Sprint(v))
	}
	return Problem{Path: path, Code: code, Params: params, Message: msg}
}
