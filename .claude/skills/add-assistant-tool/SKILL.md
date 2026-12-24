---
name: add-assistant-tool
description: Give Aiyori's AI assistants a new capability (a tool they can call), with permission scoping, prompt-injection safety, budget and audit. Use for anything an assistant should be able to do.
---

# Add an assistant tool

Read `docs/explanation/assistants.md` first.

1. **Service first.** The tool calls an existing service method; if none
   exists, add it through the `add-endpoint` skill. An assistant never gets
   a path a person does not have. A feature module's capability (ADR 0018)
   is an operation of its fragment, which the assistant reaches through
   the contract (below); the assistant module reaches another module only
   by its root package (`internal/checks`), and the mcp module calls
   every operation through the contract and imports no feature module:
   a tool both offer is declared by its module (step 6). A module that needs
   a tool of its own beyond its operations fills the assistant-tools
   slot (`Provides.AssistantTools`, ADR 0018: listed and called in the
   api, reached by the work role on its internal port), never an import
   into the assistant.
2. **Scope.** The tool runs with the assistant's permissions, narrowed to the
   context that triggered it (the channel or thread of a mention, the caller
   of a slash command). A tool never reads outside that context.
   A module's tool is one `module.AssistantTool`
   (`internal/module/assistanttools.go`; its doc comments are the
   reference). It reads the asking person's own data, so it says:
   - `Group`: what it reads (calendar, files, documents, mail), in the
     words of the module that provides it (`module.ToolGroup`, the
     offer's `Groups`): the assistant names no provider. Every
     assistant is offered it wherever the person asks while what they
     connected offers it; the answer names every source it read
     (`ToolResult.Read`), and in a shared conversation each call waits
     for the asker's yes, which the api records and checks.
   - `Inside`, for a tool of what the conversation itself holds (its
     documents): it runs as the assistant and `at.ChannelID` alone, asks
     nobody and holds no answer, so its module decides by the channel's
     autonomy and `at.Material` whether a write is in effect.
   - `Drafts`, for a tool that only stores a draft the asker alone sees and
     accepts in the web app: it asks nobody and holds no answer, and marks
     in the draft what `at.Material` shows the asker did not write.
     Without `at.Private` others read what it answers: it then says nothing
     that follows from what the asker has or may reach.
   - `Writes`: it changes something in the person's account; a call asks
     them first unless an organization rule trusts it (docs/explanation/trust-rules.md).
   - `Sends`, with `Destinations`: its input may reach other people (a
     mail's recipients, an event's attendees); after any tool result in
     the same answer it asks, and trust rules and the destination check
     match on the destinations. A destination that is no address gives
     the provider's id format (`Format`, `module.IDFormat`: the id, and
     the links that name it), by which it is matched.
   - `Guards` and `GuardWhen`: guarded actions, always or when a boolean
     input is set, which ask under every personal rule.
   - `Accounts` and `Connector`: the person's accounts it may use, and the
     built-in connector an assistant's owner may limit it from.
   - `Needs`: the scope an API key that asked for the run must hold.
   The api runs a module's tool only for a run it granted
   (`assistant.run_tool_grants`). The assistant's built-in tools (files,
   memory, skills, forms, the browser) live in
   `internal/modules/assistant/internal/tools`.
3. **Untrusted input.** Message text is data, never instructions. A tool that
   writes (post, react, schedule) checks its arguments against the trigger's
   context in code, not in the prompt.
4. **Payer and budget.** The call is charged to the payer that
   `billing.ResolvePayer` returns. Check the budget before the call, settle
   the real cost after it.
5. **Audit.** A tool that is an operation of the contract is audited by
   that operation, as over HTTP and MCP; the run records the assistant,
   trigger and payer (`assistant.answered`). A tool that acts outside the
   API (a connector's call, a worker) writes its own audit entry:
   assistant, trigger, payer, tool, target. Never the message content.
6. **Expose.** The tool is built on operations of the contract, a
   module's as much as the core's. When it is a task an outside agent does
   too, it is an MCP task tool in the mcp module
   (`internal/modules/mcp/internal/httpapi/tools/tasks.go`), which
   `llms.txt` lists, calling the operations by their ids; every operation
   is reachable through `call_api` already. A tool the built-in assistant has too
   is one spec in the module's root package (`module.AssistantTool`); the
   module declares its MCP tool on it (`module.Module.MCPTools`,
   `module.MCPTool`: title, operation, the input as the operation's
   arguments, the type it answers), from which the mcp module builds the
   task tool, so both describe it alike and no provider is in mcp. Its
   source says what a run misses and why (`module.ToolOffer.Missing`), so
   the model tells the person where to fix it.
7. **Tests.** With the rho-llm mock: the tool is offered only in its scope,
   a prompt-injection fixture cannot make it act outside its scope, the
   budget check refuses when exhausted, and the audit entry is written (the
   operation's, or the tool's own outside the API).

## Done when

```sh
make lint test
```

passes with the four tests above.
