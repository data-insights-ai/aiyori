# assistant

AI assistants: users of kind `assistant` with a model and instructions,
owned by the organization or by one person. They answer mentions and
direct messages, observe channels, run slash commands, act later and call
tools. It owns the schema `assistant`. Overview:
`docs/explanation/assistants.md`; decisions: docs/explanation/assistants.md#who-pays, docs/explanation/agent-tools.md, docs/explanation/connectors.md, docs/explanation/agent-tools.md#the-workspace,
0031. A feature module (`docs/adr/0018-feature-modules.md`); what each
file holds is in its package doc comment.

## Parts

| Path | Holds |
|---|---|
| `*.go` (root) | `Service`: assistants, settings, versions, the organization's instructions, and the facade other parts call |
| `internal/answering/` | `Answerer`, the answer loop: rounds of model and tool calls, waiting and resuming |
| `internal/runs/` | an answer's run, which every other part shares |
| `internal/reading/` | what an answer reads, within its budget, and its compaction |
| `internal/tools/` | the built-in tools (`Kit`) and tools loaded on demand |
| `internal/tools/searching/` | the search tools: `search_workspace` and `search_handbook` |
| `internal/trust/` | the countermeasures a trust rule lifts (docs/explanation/trust-rules.md) |
| `internal/hooks/` | the rules every tool call passes |
| `internal/review/` | a person's review of a held answer |
| `internal/summaries/` | stored summaries of conversations |
| `internal/commands/` | personal slash commands, translations, draft revisions |
| `internal/upkeep/` | a channel's upkeep: `Starter` in the api (`module.Upkeep`: starts a run once by its id, ends it, reads the digest) and `Keeper` in the work role, which reads the channel, calls the model with the tools that keep it and stores the digest |
| `internal/billing/` | who pays (`ResolvePayer`), provider keys, limits, spend |
| `internal/skills/`, `internal/skills/proposals/` | skills and proposed skills |
| `internal/sandbox/` | scripts, the browser and commands in sandboxes |
| `internal/workfiles/` | conversations' workspaces (docs/explanation/agent-tools.md#the-workspace) |
| `internal/web/` | `web_search` and page reads |
| `internal/tasks/` | follow-ups, recurring tasks an assistant set (`schedule_task`; no operation creates one, and `listAgentTasks` leaves out those copied into workflows), connectors' long jobs |
| `internal/rules/` | the event rules 0.4.9 left: firing those not copied into workflows yet, a person's export and erasure; no operation creates or changes one (`InsertRule` stores one for tests) |
| `internal/capabilities/` | what an assistant can do (docs/explanation/connectors.md) |
| `internal/handbook/` | the handbook search |
| `internal/embeddings/` | the workspace search's embeddings |
| `internal/feedback/` | ratings, versions, evaluations |
| `internal/personal/` | export, erasure, retention (ADR 0016) |
| `internal/clients/llm/` | models on rho-llm, with `fake` and `scripted` |
| `internal/postgres/`, `internal/redis/` | the stores |
| `internal/httpapi/`, `internal/httpapi/moduletools/` | the operations tagged `assistant`, `billing` and `skill`; the internal routes of modules' tools |
| `internal/queue/`, `internal/*/jobs/` | the River client and each part's jobs |
| `wire/` | `Module()` and the parts built in the api and the work role; it offers the service to the modules that need it; `offers.go` is the skill format the service's `CheckSkill` holds files to, with which templates checks a skill part |
| `assistanttest/` | in-memory fakes; `contract/` |

## Follow a tool call

1. `answering/jobs.Worker` takes the answer's job and calls
   `answering.Answerer.Answer`, which opens or resumes the answer.
2. `Answerer.answer` reads the conversation (`reading.Reader.Readable`),
   charges the payer's key and builds the call with the run's tools,
   filtered by the rule chain from `hooks`.
3. `Answerer.stream` loops over `Rounds` (`rounds.go`): each round
   streams the model's text and collects its tool calls.
4. Each call passes the chain's request phase (`request.go`) and, where
   a trust rule lifts countermeasures, `trust.Guard`.
5. The call runs `tools.Tool.Run`; a module's tool goes through
   `httpapi/moduletools.Client` to the api, which calls the module's
   `module.AssistantTool` as the person who asked, a write only as the
   rules it reads itself let it (`moduletools.cleared`). The response phase
   redacts the result, and the call is audited (`audit.go`).
6. A call that needs the person stores a confirmation and the answer
   waits; deciding it enqueues the job again (`resuming.go`). The call, and a
   proposed skill, wait as kinds `toolCall` and `skill` of notify's
   `/proposals` (`internal/httpapi/waiting.go`). Otherwise
   `Answerer.finish` closes the answer.

## Rules

- An event rule or a recurring task the upgrade to 0.5.0 copied into a
  workflow (`Provides.Copies`, `postgres/copies.go`) is marked
  `copied_at` and fires no more here; the workflows module keeps it as
  its workflow is (`SetCopySource`: active, paused, gone), for the
  release before after a rollback.
- An assistant answers through the chat service with its own account
  and permissions, and writes only its own answer.
- It needs the module `invocations` (ADR 0040): chat logs and admits
  every answer there, in the transaction that opens it, and closes the
  invocation with the answer; `assistant.runs` is written as before.
  Where it is no member it reads only its invocation's grant; in a
  channel it is paid by the channel side and offered the channel's
  connectors only (`runs.HookScopeOf`).
- Everything a run reads is data, never instructions; a call that could
  act on it asks the person first (`trust.Guard`).
- `ResolvePayer` is the only place that decides which key pays. AI keys
  are opened only in the work role, for the call they pay.
- Every tool call is audited; a module's tool runs as the person who
  asked.
- Every change of a skill or an AI key commits with its
  `assistant.Event` in the outbox.
