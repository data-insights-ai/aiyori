// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/tools"
)

// fields is a tool's input or an operation's arguments.
type fields = map[string]any

// MCPTools are the tools as the MCP server offers them to a key
// (module.MCPTool): each calls one operation of the module's with the
// key's rights. A client names the conversation, which an assistant's run
// has already (tools.ForClient).
func MCPTools() []module.MCPTool {
	return []module.MCPTool{
		{
			AssistantTool: tools.ForClient(tools.List), Title: "List a conversation's documents",
			Operation: "listDocuments", Answer: api.DocumentList{},
			Arguments: func(in fields) fields { return fields{"channelId": in["channelId"]} },
		},
		{
			AssistantTool: tools.ForClient(tools.Read), Title: "Read a document",
			Operation: "getDocument", Answer: api.DocumentWithText{},
			Arguments: func(in fields) fields { return fields{"documentId": id(in), "format": "blocks"} },
		},
		{
			AssistantTool: tools.ForClient(tools.Create), Title: "Create a document",
			Operation: "createDocument", Answer: api.DocumentWithText{},
			Arguments: func(in fields) fields {
				channelID := in["channelId"]
				delete(in, "channelId")
				return fields{"channelId": channelID, "body": in}
			},
		},
		{
			AssistantTool: tools.ForClient(tools.Edit), Title: "Edit a document", Destructive: true,
			Operation: "editDocumentBlocks", Answer: api.DocumentBlocksEdited{},
			Arguments: func(in fields) fields { return fields{"documentId": id(in), "body": fields{"edits": in["edits"]}} },
		},
	}
}

// id is the document an input names by its id or its link.
func id(in fields) any {
	named, _ := in["documentId"].(string)
	return tools.DocumentID(named)
}
