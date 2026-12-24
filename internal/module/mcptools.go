// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

// MCPTool is a module's assistant tool as Aiyori's MCP server offers it
// to an API key (Module.MCPTools): the same name, description and input
// schema, a task tool that calls one operation of the module's with the
// key's rights, so a client of the MCP server reads what the person's
// assistant reads. It reaches the outside service the module connects,
// unless the tool is Inside; it is read-only unless the tool Writes.
type MCPTool struct {
	AssistantTool
	// Title is the tool's title for a client.
	Title string
	// Destructive says a call may delete or overwrite.
	Destructive bool
	// Operation is the operation it calls, by its id; a key that may not
	// call it does not see the tool.
	Operation string
	// Arguments are the operation's arguments for the tool's input, as
	// call_api takes them: path and query parameters by name, "body". It
	// may change input.
	Arguments func(input map[string]any) map[string]any
	// Answer is a value of the type the operation answers (the contract's
	// generated type), which the tool answers and whose JSON Schema is its
	// output schema; nil for an operation that answers nothing, whose
	// tool answers Done.
	Answer any
	Done   string
}

// MCPToolsOf are the MCP tools the modules declare, in their order.
func MCPToolsOf(modules []Module) []MCPTool {
	var out []MCPTool
	for _, m := range modules {
		out = append(out, m.MCPTools...)
	}
	return out
}
