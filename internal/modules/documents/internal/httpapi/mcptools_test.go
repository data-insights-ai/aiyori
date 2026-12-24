// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/tools"
)

type fields = map[string]any

// The MCP tools are the assistant's by name, words and scope, each with
// its operation's arguments; a client names the conversation.
func TestTheMCPToolsCallTheOperations(t *testing.T) {
	doc := uuid.NewV7().String()
	edits := []any{fields{"op": "append", "markdown": "x"}}
	for _, want := range []struct {
		name, operation string
		answer          any
		in, arguments   fields
	}{
		{tools.List, "listDocuments", api.DocumentList{}, fields{"channelId": "c"}, fields{"channelId": "c"}},
		{tools.Read, "getDocument", api.DocumentWithText{}, fields{"documentId": "/documents/" + doc}, fields{"documentId": doc, "format": "blocks"}},
		{
			tools.Create, "createDocument", api.DocumentWithText{},
			fields{"channelId": "c", "title": "Plan"}, fields{"channelId": "c", "body": fields{"title": "Plan"}},
		},
		{
			tools.Edit, "editDocumentBlocks", api.DocumentBlocksEdited{},
			fields{"documentId": doc, "edits": edits}, fields{"documentId": doc, "body": fields{"edits": edits}},
		},
	} {
		all := httpapi.MCPTools()
		i := slices.IndexFunc(all, func(m module.MCPTool) bool { return m.Name == want.name })
		if i < 0 {
			t.Fatalf("no MCP tool %s", want.name)
		}
		got, spec := all[i], tools.Specs[want.name]
		if got.Operation != want.operation || !reflect.DeepEqual(got.Answer, want.answer) || got.Description != spec.Description || got.Needs != spec.Needs {
			t.Errorf("%s: %+v", want.name, got)
		}
		if args := got.Arguments(want.in); !reflect.DeepEqual(args, want.arguments) {
			t.Errorf("%s: arguments %+v, want %+v", want.name, args, want.arguments)
		}
	}
}
