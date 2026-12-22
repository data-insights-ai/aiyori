# mcp

The MCP endpoint (docs/explanation/agent-tools.md): every operation of the API is usable by an
agent through it (AGENTS.md, "AI first"). A feature module (ADR 0018)
that owns no data: its route is outside the contract (`x-endpoints` in
`api/modules/mcp.yaml`), for API keys alone, and each call is an
operation of the contract called as the key.

| Path | Holds |
|---|---|
| `*.go` | `ModuleName` and the `go generate` of llms.txt (the binary's role `llms-txt`) |
| `internal/httpapi/` | the endpoint (`New`, `Path`): the guard and budget of a tool call (`guard.go`), the API inside the api the tools call (`Ops`, `Fetch`), `describe_api` and `call_api` over the catalog read from the contract (`Catalog`), the listing per key, `LLMsTxt` and `ToolNeeds` |
| `internal/httpapi/tools/` | the task tools (`All`, given the modules' declared tools, which `Settings.Tasks` takes): finding, reading, writing, the record and what acts later (`tools_*.go`, `tasks.go`), each taking names instead of ids (`names.go`) and answering compactly (`compact.go`), and the modules' assistant tools as they declare them (`tools_modules.go`, `module.MCPTool`) |
| `internal/httpapi/mcpdocs/` | writes `web/public/llms.txt` (`make generate`, checked by `make check-generated` and `internal/app`'s `TestLLMsTxtIsCurrent`) and the documentation site's MCP page, a section per tool, from what `tools/list` shows a key that may call everything (`make docs-check`), linked to the API reference `internal/apidocs` writes |
| `wire/` | `Module()`: the `Endpoint` with its bounds and `keyAllows`, the scopes middleware's check of a key for the listing, and the roles `llms-txt`, `mcp-docs` and `mcp-surface` (the tools' snapshot `api/surface/mcp-tools.json`, ADR 0033) that run `internal/httpapi/mcpdocs` with every module's tools (`module.CommandCore.MCPTools`) |

- The catalog is the contract: an operation added to `api/core.yaml` or a
  fragment is reachable through `call_api` at once. A task tool composes
  operations by their ids, and a key sees only the tools whose operations
  it may call.
- Each operation of a tool call is its own request with the caller's
  context (`module.Calls`): the same scopes, limits and services as a call
  over HTTP.
- A module's assistant tool is an MCP task tool as the module declares
  it (`module.Module.MCPTools`): the same spec, its title, the operation
  it calls and the type that answers. The module imports no feature
  module and knows no provider; only the binary, through the module
  list, hands it every module's tools (`module.Core.MCPTools`).
- llms.txt, the site's MCP page and the built-in assistants' tools share
  one source for names and descriptions.
- `initialize` names the server (`aiyori`) and its release and announces
  `tools.listChanged`; no tool's output schema closes an enum, so a
  client of an older release takes a value it does not know (ADR 0033).
  Both are tested with every module's tools in `internal/app`.
