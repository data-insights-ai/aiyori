# agents

Outside agents and apps reach Aiyori's assistants (docs/explanation/agent-tools.md): an A2A 1.0
server (JSON-RPC binding and a card per assistant) for agents, and an
AG-UI endpoint for apps that embed an assistant. A feature module (ADR
0018) that owns no data: its routes are outside the contract
(`x-endpoints` in `api/modules/agents.yaml`), for API keys alone, and
every step is an operation of the contract called as the key.

| Path | Holds |
|---|---|
| `*.go` | `ModuleName` |
| `internal/httpapi/` | the endpoints (`New`, `Patterns`): A2A's methods and card, AG-UI's runs, the follower of an answer and the asking through the API |
| `wire/` | `Module()`: the `Endpoint` with the bounds the api's routes do not set, and the role `a2a-surface` that writes the card's snapshot `api/surface/a2a-card.json` (`make generate`, ADR 0033) |

- Neither endpoint holds state or permissions of its own: each step is
  an operation's own request with the caller's context (`module.Calls`),
  so the key's scopes, its channels and the audit decide as over HTTP.
- A message an agent sends is posted as the key's account; the answer is
  followed by id through `getMessage`. A tool call that waits for a
  confirmation is A2A's `input-required` or AG-UI's interrupt. Approving
  it needs a key with `assistant-confirmation:write` (docs/explanation/trust-rules.md), refusing
  it only `assistant:write`; without the scope the call waits for the
  person.
- A request declares its hops (`chat.AgentHopsKey`, which the connectors module's A2A client sends); past `chat.MaxAgentDepth`
  it is refused, so agents that call each other stop.

## Answer states

An answer's state (`AnswerState` in the contract) maps onto each
protocol. An A2A task's id is the reply's, its context the conversation.
An AG-UI run starts with `RUN_STARTED` and streams the text as it grows
(`TEXT_MESSAGE_START`, `TEXT_MESSAGE_CONTENT`, `TEXT_MESSAGE_END`). An
answer whose text changed after it was streamed ends with a second
message (its id ends in `:final`) that holds the whole text and replaces
the first.

| Answer | A2A task state | AG-UI run ends with |
|---|---|---|
| no answer on the message | `TASK_STATE_WORKING` | `RUN_FINISHED`, outcome `success` |
| `writing` | `TASK_STATE_WORKING` | `RUN_ERROR` code `timedOut` if it is still writing when the stream's time ends |
| `queued` | `TASK_STATE_SUBMITTED` | as `writing` |
| `waiting` for a confirmation | `TASK_STATE_INPUT_REQUIRED`, the message says what the call would do | `TOOL_CALL_START`, `TOOL_CALL_ARGS`, `TOOL_CALL_END`, then `RUN_FINISHED` with an interrupt whose id is the confirmation's |
| `waiting` for anything else, or its confirmation not found | `TASK_STATE_WORKING` | as `writing` |
| `done` | `TASK_STATE_COMPLETED`, the text as the artifact `answer` (`text/markdown`) | `RUN_FINISHED`, outcome `success` |
| `failed` | `TASK_STATE_FAILED`, the message names the problem | `RUN_ERROR`, code the answer's problem |

An AG-UI client resumes an interrupt with `{"approved": true}` (or
`{"confirm": true}`) to run the call; anything else refuses it. A failed
API call during a run is a `RUN_ERROR` with its text.
