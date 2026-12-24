// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// board has a data set part, a workflow that fills it and a document that
// shows it.
const board = `{
 "id": "board", "version": 1,
 "texts": {"en": {"title": "Board", "summary": "Shows figures.", "parameters": {"channel": "Channel"}}},
 "parameters": [{"name": "channel", "type": "channel", "example": "Team"}],
 "parts": [
  {"kind": "agent", "as": "direct", "displayName": "Board"},
  {"kind": "dataset", "as": "figures", "channelId": "{{params.channel}}", "name": "Figures", "keyColumn": "day",
   "columns": [{"name": "day", "type": "time"}, {"name": "value", "type": "number"}]},
  {"kind": "workflow", "scope": "channel", "channelId": "{{params.channel}}", "name": "Fill", "definition": {"trigger": {"kind": "webhook"},
   "steps": [{"id": "fill", "kind": "dataset", "dataSet": "{{params.figures}}",
    "cells": {"day": "{{trigger.body.day}}", "value": "{{trigger.body.value}}"}}]}},
  {"kind": "document", "channelId": "{{params.channel}}", "title": "Board", "markdown": "In {{params.channel}}: {{params.figures}}"}]}`

// Each change of board is one problem at its field.
func TestTheCheckNamesEachProblemOfADashboardsParts(t *testing.T) {
	if _, problems := check(t, board); len(problems) != 0 {
		t.Fatalf("checked %+v", problems)
	}
	const columns = `"columns": [{"name": "day", "type": "time"}, {"name": "value", "type": "number"}]`
	const step = "/parts/2/definition/steps/0"
	for name, c := range map[string]struct {
		from, to string
		path     string
		code     workflows.Code
	}{
		"a cell of no column":     {`"value": "{{trigger`, `"amount": "{{trigger`, step + "/cells/amount", definition.CodeUnknownColumn},
		"a row without its key":   {`"day": "{{trigger.body.day}}", `, ``, step + "/cells/day", workflows.CodeNeeded},
		"a data set by id":        {`"dataSet": "{{params.figures}}"`, `"dataSet": "` + uuid.Max().String() + `"`, step + "/dataSet", definition.CodeParameterType},
		"a channel as data set":   {`"dataSet": "{{params.figures}}"`, `"dataSet": "{{params.channel}}"`, step + "/dataSet", definition.CodeParameterType},
		"a direct place":          {`"title": "Board", "markdown"`, `"title": "{{params.direct}}", "markdown"`, "/parts/3/title", definition.CodeParameterType},
		"a title and a section":   {`"title": "Board", "markdown"`, `"title": "Board", "section": "purpose", "markdown"`, "/parts/3", definition.CodeTitleOrSection},
		"a section nobody writes": {`"title": "Board", "markdown"`, `"section": "decisions", "markdown"`, "/parts/3/section", workflows.CodeOneOf},
		"no columns":              {columns, `"columns": []`, "/parts/1/columns", workflows.CodeList},
		"another scope":           {`"scope": "channel"`, `"scope": "workspace"`, "/parts/2/scope", workflows.CodeScope},
	} {
		raw := strings.Replace(board, c.from, c.to, 1)
		if raw == board {
			t.Fatalf("%s: nothing replaced", name)
		}
		_, problems := check(t, raw)
		found := false
		for _, p := range problems {
			found = found || p.Path == c.path && p.Code == c.code
		}
		if !found {
			t.Errorf("%s: %+v", name, problems)
		}
	}
}
