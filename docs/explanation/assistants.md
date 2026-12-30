# How assistants are built

For contributors who change assistants or billing. What an assistant
reads, sends and may do, and what each admin setting does, is in
[AI assistants for admins](assistants-for-admins.md). The decision is
[ADR 0040](../adr/0040-agents.md); its parts in detail:
[Agents](agents.md) (invocations, grants, runtimes),
[Agent tools and sandbox](agent-tools.md) (connectors, skills, hooks,
sandbox, MCP, A2A, the workspace), [Connectors](connectors.md) (the
person's connectors, tools on demand), [Trust rules](trust-rules.md)
and [OAuth for MCP clients](mcp-oauth.md); triggers, billing and limits
are under [Who pays](#who-pays). The module's packages and the path of
one tool call are in `internal/modules/assistant/README.md`; variables
in [Configuration](../reference/configuration.md).

## Rules no tool checks

- An assistant reads and writes only through the chat service, with its
  own account and permissions.
- A tool acts only on the conversation of its trigger; code checks the
  target, never the prompt.
- Everything a run reads (messages, summaries, tool results, skill
  files, script output, pages) goes to the model as material. Only the
  system prompt and an approved skill's `SKILL.md` instruct.
- A call that could carry out what the model read asks the person
  (taint, `trust.Guard`): after a tool result, and from the first call
  when the run's context holds text the asker did not write, unless the
  call sends only the asker's own words. A run nobody waits on refuses
  such a call.
- `billing.ResolvePayer` alone decides which key pays.
- Provider keys and connector tokens are opened only in the work role,
  for the call they pay or serve.
- Every tool call writes `assistant.tool_called`, by identifiers, never
  input, result or message text.
- A module's tool runs in the api, as the person who asked, only under
  the run's grant (`assistant.run_tool_grants`).
- Loading tools on demand never widens what a run may call.
- Only a browser session creates a trust rule or a connector sign-in,
  removes a rule that limits assistants, or widens the trust policy.
- A new tool follows the `add-assistant-tool` skill.

## Parts

An assistant is a user of kind `assistant` owned by the organization or
one person. Identity holds the account; the `assistant` module holds
provider, model, instructions and settings.

| Part | Code |
|---|---|
| Account, who may add it (`Addable`) | `internal/identity` |
| Settings, versions, the organization's instructions | `internal/modules/assistant` (root) |
| The answer message: state, steps, stop, take over | `internal/chat/answers` |
| Answer loop: prompt, rounds, request phase, waiting, observing | `assistant/internal/answering` |
| Reading, compaction, what a run remembers | `assistant/internal/reading` |
| Run: trigger, payer, slots, transcript, people's refs | `assistant/internal/runs` |
| Built-in tools, on-demand loading, connector index | `assistant/internal/tools` |
| Rules (hooks) | `assistant/internal/hooks` |
| Countermeasures of trust rules | `assistant/internal/trust` |
| Held answers reviewed by the asker | `assistant/internal/review` |
| Billing: payer, keys, limits, spend | `assistant/internal/billing`, `assistant/internal/redis` |
| Slash commands, translation, draft revision | `assistant/internal/commands` |
| Event rules 0.4.9 left until their copy | `assistant/internal/rules` |
| Follow-ups, recurring tasks not copied yet, long jobs | `assistant/internal/tasks` |
| Workspace search | `assistant/internal/embeddings`, `internal/chat/search` |
| Handbook search | `assistant/internal/handbook`, `docs/handbook.go` |
| Ratings, versions, evaluations | `assistant/internal/feedback` |
| Skills and proposals | `assistant/internal/skills` |
| Scripts, browser, commands | `assistant/internal/sandbox` |
| Workspaces | `assistant/internal/workfiles` |
| Web fetch and search | `assistant/internal/web` |
| Model calls on rho-llm | `assistant/internal/clients/llm` |
| Connectors (MCP, A2A, OAuth, tokens) | `internal/modules/connectors` |
| Record, reminders | `internal/modules/memory`, `internal/modules/reminders` |
| Aiyori as MCP server, A2A, AG-UI | `internal/modules/mcp`, `internal/modules/agents` |

The api handles requests, seals keys and tokens and enqueues jobs. The
`work` role runs every job that calls a model, a connector or a sandbox,
holds the AI keys' private key and reaches providers only over `egress`
([ADR 0013](../adr/0013-egress.md)). Jobs run on River in PostgreSQL.
Models come from rho-llm's registry; `AI_PROVIDER=fake` is a model
without network for tests, `scripted` (demo mode only) replays fixed
tool calls.

## Triggers

| Trigger | Reads | May do | Payer side |
|---|---|---|---|
| `mention` | the thread, or the channel | reply, react, tools; in a direct conversation of people less (no react, proposals, forms, workspace search, API-reading scripts, acting later) | channel |
| `direct` | the conversation or the reply's thread | reply, tools | personal |
| `observe`, `observeReply` | the thread or channel up to the message | react, reply | channel |
| `eventRule` | the channel up to the message | reply, react; nothing that writes or acts later | channel |
| `workflow` | the channel or the run's thread; the step's instruction, and what it names as material | reply, propose entries; a write under a trust rule marked "also unattended", the owner's or the organization's; nothing that acts later | channel |
| `command` | what the caller reads | a private answer | personal |
| `followUp`, `task` | the thread it was set in; a task's channel as the owner | reply | as the run that set it; `task` personal |
| `meeting` | the transcript's thread | reply, `propose_entries` | channel, for the feed's creator |
| `evaluation` | example questions | an answer per side | the assistant's owner |
| `embed`, `search` | message texts, a question | vectors | see [Asking the workspace](#asking-the-workspace) |

A trigger from a message is enqueued in the transaction that stores the
message. Event rules fire from the outbox relay after commit. A
workflow's assistant step (ADR 0037) opens its answer through
`WakeAssistant` for the workflow's owner, who requested it: the run
starts within the owner's own runs of the hour (`AI_RUNS_PER_PERSON_PER_HOUR`) and
within the event-rule runs of the hour of the workflow's channel, which
pays it (`billed_channel_id`) wherever the step answers; the run names
its workflow run. A workspace workflow's step has no owner: it is for
the workflow's own account, and `Wake.Unowned` keeps it out of every
person's hour, so only the channel's event-rule runs count it. Chat
opens such a wake only for an external agent asking without a key. The
answer's run rebuilds the account held to the channel that pays
(`runs.AskerOf`, a keyed caller limited to that channel): its tools,
search, citations and the material it reads reach that channel alone,
though the account is a member of every channel with the label. A
person's own workflow's step (`Wake.Personal`) has no channel to pay
it: its person's personal side pays (`billing.ResolvePayer` with
`Call.Personal`), and it counts in that person's runs of the hour alone,
not in any channel's event-rule runs. The step's instruction is the only text that
instructs: the values it names come as material, and a message as its
id, whose text the run reads as the owner when it starts.

## Answering

Chat asks the invocations module (`chat.Invocations`, ADR 0040) about
each asked assistant in the message's transaction, which logs the call
and admits it, then opens a reply in state `queued` (at most three per
message; an assistant's message asks none) and enqueues
`assistant.answer`. A refused call still posts the message; its reply
closes at once with the problem (`agentUnreachable` for a module
switched off or a chain past `chat.MaxAgentDepth`, `rateLimited` past a
cap). The job reads through chat (`Messages`, `Replies`),
has billing resolve and check the key, then streams rounds of model
calls and tool calls into the reply. Every write checks again that the
assistant is enabled and a member, or, where it is no member (a direct
conversation of people, or a channel once the workspace allows mention
without membership), that its reply is its open invocation's
(`chat.Access.Invocations`): it reads only that invocation's grant, the
conversation or the thread up to the message, and writes only that
reply. In such a channel it is paid by the channel side and offered the
channel's connectors only. The answer closes `done` or `failed` with a
`chat.AnswerProblem`, which closes its invocation; the run goes to
`assistant.runs` with usage and cost, the audit gets `assistant.answered`.

A job that a deploy, a crash or a database that is gone for a moment
cut off runs again and goes on where it
was: `assistant.answer_progress` keeps each round once its tools ran,
with the text and the cost so far, until the answer ends. However it
ends, that cost is recorded and charged once; a sweep does it for a run
that is gone. A call that
writes is marked before it runs, and does not run when the mark cannot
be stored, so none runs twice. A call cut off while it ran may have
acted or not: Aiyori does not make it again and the model is told to
check first. A person's yes is kept the same way until its call begins.
What a crash loses is the cost of the model call it cut off; a stop of
the work role records that too.

Stopping or taking over enqueues `assistant.stop`, which ends the model
call and sandbox runs. A sweep closes answers left open past
`AI_STALE_ANSWER_AFTER`. Slots and rate limits: `AI_MAX_RUNS`, `AI_MAX_RUNS_PER_PERSON` (Redis leases),
`AI_RUNS_PER_PERSON_PER_HOUR`.

## Conversation context

The assistant's own answers are its turns; every other message is a
JSON part of a user turn, in a fixed order so the next call appends and
hits the prompt cache. Authors and mentions are refs (`p-…`); a last
part lists the named people. The model mentions with `<@ref>`, which
`Roster.Mentions` turns into a mention only of a member (at most ten,
none when the asker's key lacks `chat:write`); `mentions.OfAnswer`
decides whom a done answer notifies. Past the budget, old messages fold
into a stored summary per assistant and conversation; editing or
deleting a covered message drops it. The channel's record and the
person's notes come as one data part. Budget, folding and cache
breakpoints: `reading/compaction.go`, `answering/prompt.go`.

## The system prompt

Three layers, in order: Aiyori's fixed rules for the run kind
(`runs.System`, `commandRules`, the observer's `judge`); the
organization's instructions (`assistant.organization_instructions`);
the owner's instructions. Layers 2 and 3 sit between tags named by a
nonce, an HMAC of both texts under a per-process key
(`runs.Instructions.Layers`), so no stored text can close its layer and
forge another. Translation, draft revision and compaction carry neither
layer.

## Tools

The built-in tools and who is offered them are in `tools.Kit`; the
workspace and web tools in [Agent tools and sandbox](../explanation/agent-tools.md#the-workspace). Observers and event rules get
no writing tool. A workflow's step proposes entries and is offered a
writing tool only where a trust rule marked "also unattended" names it
(`tools.Unattended`, `Chain.Unattended`): the owner's, held to the
organization's caps, or the organization's. A call runs only when such
a rule holds for each of its destinations under the organization's
policy as it is at that write (`Chain.Current`); any other is refused,
as nobody is asked, and nothing acts later. The step runs
with the owner's grant, without a key (`jobs.grantOf`), so the owner's
own accounts' tools act as the owner. What each command gets is
`commands.commandTools`.

### Tools on demand

Connectors' tools, remote (`<server>__<tool>`) and built-in (calendar,
Drive, documents, mail), are loaded on demand ([Connectors](../explanation/connectors.md)); Aiyori's own
tools are offered from the first round. The system prompt carries an
index of connectors and of what the run misses and where to fix it
(`tools.Index`, `module.ToolOffer.Missing`). `find_tools` loads through
the provider's own tool search where rho-llm reports
`CapabilityToolSearch` (`defer_loading`, `tool_reference`); elsewhere
`load_tools` and `call_tool`. Rules:

- The loaders reach only tools left after every filter
  (`Chain.Offers`, `ForAsker`, `ForVisitor`, no writing tool where
  nobody asked). Rules and audit see them as `tool-search`.
- A loaded tool's call, also through `call_tool`, is that tool's call
  for rules, audit, confirmation, limits and `ConfirmAfterResult`.
  Aiyori checks its input against the schema and fetches no `$ref`.
- What was loaded follows from the run's rounds (`tools.Loaded`), so a
  resumed run keeps it.
- The offered tools stay the same during a run and between runs of a
  conversation, as they lead the cached prompt prefix.
- A failing source drops only its own tools
  (`module.AssistantToolSources`).

### Inside the conversation

A module's tool that reads and changes what the conversation itself holds
(`module.AssistantTool.Inside`: `list_documents`, `read_document`,
`create_document`, `edit_document`, `open_channel_document`,
`create_data_set`) runs as the
assistant, held to the conversation that asked. It is offered from the
first round, holds no answer and asks nobody; a rule may still deny it. A
workflow's step gets the documents' tools too; observers, event rules and
a visitor get none.
An assistant that is no member has none of these tools
(`tools.ForVisitor`), and its prompt says why and who can add it
(`tools.Index.Visitor`).

`create_document_in_channel` is offered only in a person's direct
conversation with the assistant. It writes as the assistant in a channel
where the person may write too, with the key they asked with. The person
confirms every call, whatever their trust rules, because the text leaves
their conversation.

The call carries what the run read (`ToolArgs.Material`), of which the
module trusts only messages it reads again, and the grant names the
workflow's run it comes from (`run_tool_grants.workflow_id`). Whether a
change is in effect or a suggestion is the module's to say ([Record, documents and polls](../explanation/documents-and-polls.md)).

### Drafts for the person

A tool that only stores a draft the asker decides about
(`module.AssistantTool.Drafts`: `propose_workflow`, with
`workflow_kinds`) asks nothing and holds no answer: accepting the draft
is the yes. As the answer is not held, such a tool says nothing of the
asker where others read it (`AssistantToolContext.Private`, from the
run's grant): neither which connectors are theirs nor which check of
their rights refused a draft. It acts as the asker, within the scopes of the key they asked
with, is loaded on demand and gets the run's material, so its module
marks in the draft what came from no text of the asker. Unattended runs,
workflow steps, visitors and guests have none
([Workflows](../explanation/workflows.md#proposed-by-an-assistant)).

### The person's own accounts

The modules' tools (Google calendar, Drive, documents, mail) follow the
asker's connected accounts (`BuiltinTools`, [Connectors](../explanation/connectors.md)), not the
assistant's settings. The api lists and calls them only while the
asking key has the tool's scope, as the asker (`moduletools.granted`);
a command's grant has the place `command`. The answer names every
source read (`withSources`).
The api checks a write's grant, scope and hold, and decides its rules
itself (`moduletools.cleared`): it prepares the call as the work role
does (`tools.ModuleCall`) and runs the same evaluator (`hooks.Chain`)
on the rules and the policy it reads from its database. A denial
refuses the write. One that asks runs only on a yes that
`acceptProposal` of the call wrote (`confirmations.confirmed_by`,
which the work role cannot write), for this run and exactly this tool
and input (`callHash`), and only once (`spent_at`); one a trust rule
lifts runs when the api finds that rule holds and the call stays within
the rule's hourly caps, which the api counts. Only the api writes that
count (`assistant.trust_uses`), so a work role that is taken over can
neither reset it nor run a module's write past it. One check of a
module's write stays with the work role: the judge, which a trust rule
calls for a new destination after the run read something (taint),
because only the work role knows what the run read. A work role that is
taken over can therefore skip the judge, within the rule's level and
caps. A tool that only reads runs on its grant alone. The work role's
own tools (web, browser, sandbox, connectors) have the api count their
calls too (`/internal/assistant-tools/trust-uses`), only under a rule of
the run's own chain, but the work role runs them itself, so every check
on them stays its own.

In a shared run, before `moduletools` returns such a result, the api
holds the answer for the asker (`HoldAnswer`,
`messages.answer_held_for`). A held answer takes no step, file, form,
reaction, proposal or long job; triggers on `chat.messages` and
`chat.message_versions` (chat 00020) keep the work role to open answers
of its own. The finished text waits in `assistant.answer_previews` until
the asker posts exactly that text (`textHash`, `ReleaseAnswer`) or keeps
it private (`keptPrivate`). A task or follow-up set by a granted run
wakes with a grant of its own (`WakeGrantTx`); one the work role made up
gets nothing.

The same tools as MCP task tools are one spec per module
(`module.Module.MCPTools`), so both describe a tool alike.

## Rules and trust

Every call passes the rule chain (`Chain`): the organization's first,
then the assistant's and the channel's, or the person's; a denial wins.
Rules match the parsed input, so `messages/<id>` matches however the
model spelled it. Before the call a rule allows, denies or confirms;
after it, rules redact or cut the result. Which calls ask by default,
which always ask and how a trust rule lifts them:
[Trust rules](../explanation/trust-rules.md) and the admin page's
[What an assistant does on its own](assistants-for-admins.md#what-an-assistant-does-on-its-own).
Countermeasures (taint, known destinations, judge, hourly caps in
`assistant.trust_uses`) are `assistant/internal/trust`; destinations are
compared in one form (`module.Disguised`,
`module.ToolDestination.Format`, `module.IDFormat`).

A call to confirm stores the rounds so far and the answer waits.
`acceptProposal` decides a call only while the stored call still
has the `callHash` the person was shown, else 409, and enqueues the job
once. An answer gets no link preview, as a link could carry out what the
assistant read.
An API key approves a call only with the scope
`assistant-confirmation:write`, which the person grants knowingly: the
agent holding it then approves its own assistant's calls ([Trust rules](../explanation/trust-rules.md)).
Refusing a call or answering a question needs only `assistant:write`.

## Observe mode

The observer's provider's cheapest priced model answers `none`, `react`
or `reply`; code reads only those, and `reply` opens an answer of the
assistant's own model. The observer is the requester; the channel side
pays. At a cap or a billing refusal chat pauses observing
(`PauseObserving`); a change of key, limit or policy lifts a billing
pause (`LiftBillingPauses`). Messages of assistants and service
accounts start no decision.

## Event rules

Since 0.5.0 an event rule is a workflow (ADR 0037): no operation
creates or changes one. The rules 0.4.9 left fire as described here
until the upgrade copies them into workflows of the same id; a copied
rule fires no more. They are heard from `message.posted` and
`member.added` as River jobs.

| Kind | Fires on | Does |
|---|---|---|
| `message` | a person's message with the rule's words, RE2 pattern or sender | runs the assistant in the message's thread |
| `file` | a person's message with a file | the same |
| `member` | a person who joins, once | runs the assistant in the channel |
| `question` | a confirmed open question still open after `afterMinutes` | reminds the person asked, without a model |
| `actionItem` | an action item open `afterMinutes` past its date | reminds its owner, without a model |

A match opens an answer through `WakeAssistant`, once per message and
assistant, within `AI_EVENT_RULE_RUNS_PER_CHANNEL_PER_HOUR`. Its answer
fires no rule, so rules cannot chain. The reminder kinds run in the
api's tasks round.

## Acting later

`create_reminder` goes through the reminders module. `schedule_followup`
stores a row in `assistant.tasks`; the api's tasks round opens a queued
answer when one is due. A woken run asks nobody and sets at most one
follow-up; a chain ends at three. `schedule_task` is the workflows
module's tool (`workflows/internal/owntask`, a module tool the api
calls): offered to a person's own assistant in their direct
conversation while they wait, it creates their own workflow as them,
with the key they asked with, only after their yes, which no trust rule
lifts (`module.AssistantTool.Confirm`); a rule of the channel it answers
in or reads matches it. A recurring task 0.4.9
stored runs until the copy round makes it a workflow and then leaves
`listAgentTasks`. A connector's MCP
task or unfinished A2A task is a long job in the same table, followed by
the work role.

## Record and notes

`propose_entries` writes decisions, open questions and action items, in
effect or as proposals by the channel's autonomy and the foreign-input
rule ([Record, documents and polls](../explanation/documents-and-polls.md)); a person confirms, rejects or undoes each
(`internal/modules/memory`). Notes are a
person's, per own assistant, read by nobody else.

## Polls

`create_poll` makes the assistant's open answer the poll, as
`show_form` puts a form on it, never a message its input names ([Record, documents and polls](../explanation/documents-and-polls.md)): the work role writes only assistants' answers. The question
names the poll's choice; the assistant writes it in its answer too. One
poll per answer, and none beside a form. It is a
writing tool under [Trust rules](../explanation/trust-rules.md), as posting is, and needs `chat:write` on
the asking key. A visitor's answer, an observer and an event rule do
not get it; a workflow's step only under a rule marked "also
unattended". Its votes wake no run: the assistant reads the poll as any message,
as material. The MCP task tool of the same name takes the conversation
and thread besides and posts through `postMessage`.

## Asking the workspace

`searchWorkspace`, the MCP tool and the assistant tool are one search
(`internal/chat/search/workspace.go`): keyword and vector hits fused by
reciprocal rank. The query filters by the audience (the caller, or every
non-assistant account of the conversation) before any text is read;
links in a finished answer are checked again (`chat.Service.Citable`).
Triggers queue new and edited texts (`chat.embedding_queue`); the work
role embeds them (`assistant.embed`) into pgvector. The api relays a
question's embedding through Redis and finds by words alone without it.
Documents and entries of the record come beside the messages by words
([Record, documents and polls](../explanation/documents-and-polls.md), "Search"), within the
scopes of the key that asked; the link of one is its message's, which the
check at citation covers.

## Answering about Aiyori

`searchHandbook` and its tools search the handbook pages
(`docs/how-to/use`, `docs/how-to/administer`) embedded in the binary,
by BM25 on `search.Words`. Administration pages only for a caller who
acts as admin. `runs.HandbookRule` tells the model to search in English,
answer in the person's language and link what it used.

## Slash commands, translation and draft revision

These answer one person privately, as the caller through chat's
`BodyReader`, so the assistant need not be a member. The api stores an
empty answer in Redis and enqueues the job; the work role streams into
it with `command.answer.updated`, and it expires after
`AI_COMMAND_ANSWER_TTL`. Translation and draft revision use a fixed
system prompt; a draft is dropped from the request once the call is
built (`forgetDraft`), and an encrypted conversation is refused first.

## Who pays

The trigger decides who sees the result and which side pays:

| Trigger | Result | Pays |
|---|---|---|
| mention, observe mode, an event rule or a workflow's `agent` step in a channel | a message | channel side |
| a channel's upkeep ([Record, documents and polls](documents-and-polls.md#upkeep)) | entries of the record, edits of the channel document and a digest | channel side |
| mention in a direct conversation of several people | a message | channel side; under `channel_and_user` the person |
| a direct conversation of one person and one assistant | a message | personal side |
| slash command, translation, draft revision, a person's task | private | personal side |

Personal questions are slash commands, never stored as a message. An
assistant mentioned in a direct conversation of people answers there
but never joins it. Only an admin turns on observe mode, as it sends
every message to a provider and spends the channel side's money.

Keys belong to the organization, a channel or a person, one per
provider each. The policy `ai_billing` names the owners whose keys pay:

| `ai_billing` | A mention in a channel, observe mode, an event rule | A mention in a direct conversation of several people | A direct conversation with the assistant, a slash command, a translation |
|---|---|---|---|
| `organization` (The organization pays everything) | the organization | the organization | the organization |
| `channel_and_user` (Channels and people pay their own) | the channel | the person (personal side) | the person |
| `mixed` (Channels pay, else the organization; people pay their own) | the channel, else the organization | the organization | the person |

The first owner with a key of the assistant's provider pays; no other
model answers in its place (`wrongProvider`).
`billing.ResolvePayer` is the only place that decides; its table test
covers every policy, conversation and trigger. Spend lives in Redis and
is summed from `assistant.runs` again when Redis lost it or it is older
than ten minutes. A run names one key, the last that paid: when the key
changes while an answer waits or is cut off, each key is charged its own
calls at once, but the next sum and the usage pages count the whole run
under the last one.

**Keys are sealed to the work role.** Provider keys and the remote
connectors' tokens are write-only and envelope-encrypted with HPKE
(X25519) under the AI keys' pair, bound to id, owner and provider: the
api, which stores them, holds only the public key and opens none; the
work role, which alone calls providers and remote connectors, holds the
private key. It also revokes a deleted connection's tokens, in a job
the api enqueues. A remote token's seal is bound to where the work role
sends it (issuer, token and revocation endpoints, client, resource), so
the api, which writes connections and jobs, cannot have one sent
elsewhere; tokens sealed before are bound by the work role while their
row still names the endpoints the upgrade found, with the api stopped.
The tokens the api uses itself, of built-in connectors and meeting
feeds, are under `SECRETS_KEK`, which the work role does not hold.
X25519 is not post-quantum; X-Wing replaces it once `openssl` makes its
keys.

**Limits** are US dollars per key and month, with a default per person
on organization keys, plus run caps per hour. A call checks the spend so
far and settles its cost after, so concurrent answers pass a limit by at
most their own cost. A model without a known price is refused while a
limit applies.

Weighed and left: every use on the caller's key (no single bill) or on
one organization key (no team, personal or channel budget); an assistant
that joins a people's conversation when asked (it would read every later
message); observe mode for channel owners (spends money that may be the
organization's) or billed to the author (who did not ask); personal
questions as private mentions (the message would be in the channel's
history); draft revision in the browser (it holds no provider key);
another provider's model answering (hides a misconfiguration); reserving
the worst case before a call (refuses calls a nearly full budget could
pay); keys only in the environment (an operator and a restart each); one
symmetric key for the api and the work role (a compromised api would
open every provider key), or the api asking the work role for each key
(it needs none).

## Feedback

A rating counts for the settings version that answered; a version is
saved when provider, model, instructions or browser change.
Evaluations run on their own River queue, one at a time, without tools.

## Skills

Agent Skills folders, pinned by a SHA-256 digest and bound to the
organization, a channel, a person or an assistant ([Agent tools and sandbox](../explanation/agent-tools.md)). No run
uses a skill before someone approves its digest; one with scripts only
an admin approves. `read_skill` checks the digest on every read.
`metadata.network`, `cpu`, `memory`, `timeout` and `api: read` size and
open a script run.

`propose_skill` stores a pending proposal, never used, from a run a
person asked for with a key that has `skill:write`. It asks first when
someone it tells does not read the conversation, or after any tool
result. Whoever may write the skill accepts it (`acceptProposal`, which
writes it as `replaceSkillFiles` or `createSkill` would, as them) or
rejects it (`rejectProposal`); either deletes the proposal.
Proposals are personal data of both people (export `skillProposals`).

## Sandbox

Scripts (`run_skill_script`), the browser (`use_browser`) and workspace
commands (`run`) run in OpenSandbox, admitted in PostgreSQL within the
`SANDBOX_*` limits; the answer waits with `waitingFor: sandbox`.
Isolation, networks and the browser proxy: [Agent tools and sandbox](../explanation/agent-tools.md). Workspace files go
through the api's internal routes (`workfiles/httpapi`), naming the
answer or command, from which the api reads the conversation
([Agent tools and sandbox](../explanation/agent-tools.md#the-workspace)). Web tools use the egress client and run nowhere while the
answer is held.

## MCP and outside agents

`POST /api/v1/mcp` serves task tools plus `describe_api` and `call_api`
(`internal/modules/mcp`); every call is the operation's own request
inside the api. The agents module serves A2A 1.0 and AG-UI; a request
posts a message that mentions the assistant, so the run is a mention's.
A run declares its hops (`aiyori.hops`); at `MaxAgentDepth` it is
offered no agent. Details: `internal/modules/agents/README.md`.

## Invocations

The module `invocations` (`internal/modules/invocations/README.md`,
`AlwaysOn`; `assistant` and `integrations` need it) is the one log of
every agent call and decides what an agent reads where it is no member.
Chat calls its port `chat.Invocations` in the transaction that stores
the message or the wake; without the module chat's default refuses
every mention without membership.

| Agent | Account | Where it is no member |
|---|---|---|
| `hosted` | an assistant | answers in a direct conversation of people as before (the conversation); in a channel only behind the workspace's and the conversation's switch, with the thread, paid by the channel side and with only the connectors [Agent tools and sandbox](../explanation/agent-tools.md) allows that channel |
| `external`, askable | an external agent of a person or the organization with a webhook and its owner's opt-in | gets the webhook `accountInvoked` with an `InvocationEnvelope` (ids, grant, read handle, never text), reads its grant with the handle and its own key or OAuth grant, and answers by posting its reply; a person's only where its owner is a member |
| `external`, not askable | such an external agent without the webhook or the opt-in | never asked; reached as a member as before |

A workflow's account (a workflow's or an integration's) and a system
account (a provisioning connection's or a meeting feed's) are no agents:
never listed among them, never asked where they are no member, whatever
keys they hold. `/agents` is the one collection of agents of both
runtimes ([Agents](../explanation/agents.md), "One thing: the agent"); a hosted agent's settings,
versions, evaluations and notes are under it, and so are an external
one's keys, webhook and envelope.

- **A member** answers as before and is logged with trigger
  `membership`, uncapped; an external agent that is a member gets
  `accountReached` as before, never an envelope.
- **The grant** defaults to the thread (hosted) or the message
  (external). A channel's owners set it per agent (`agentGrant` system
  line, [System messages](../explanation/system-messages.md); a banner names agents that read more than the
  message); in a direct or group conversation it grows past the message
  only with every person's yes. It is capped by what the asker reads,
  for a person's external agent by what its owner reads, and where a
  guest is a member by what the guest reads. Encrypted conversations
  and guest askers admit none.
- **Depth and caps.** A message an agent posts is as deep as the highest
  hops of its open invocations there; past `chat.MaxAgentDepth` (3) the
  invocation is refused. `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` and
  `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` cap every runtime, counted
  in the api for a mention and in the work role for a wake; a hosted
  run keeps `AI_RUNS_PER_PERSON_PER_HOUR` and the keys' budgets too.
  A mention of an assistant in a direct conversation it is no member of
  is such an invocation, so it counts against the asker's 30 per hour
  as well. The conversation is counted first, so a mention it refuses
  takes nothing of the asker's; a wake no person asked counts against
  its agent.
- **Refusals.** A refused call posts the message all the same; its reply
  closes as `agentUnreachable` (a module switched off, a chain too deep,
  an outside agent that cannot be reached) or `rateLimited`. The other
  refusals (switches, guest, encryption, policy) ask no agent, as a
  mention of one that is no member did before.
- **The read handle** lasts 15 minutes from the envelope (for a
  workflow's step until its deadline, 7 days at most) and ends with
  the reply and every event ADR 0040 lists (`ends.go`); an external
  reply still open then fails as `timedOut`.
- **Switches.** The workspace's switch (Administration → Agents) ends
  every outside agent's handle; switching off `integrations` ends them
  and refuses new external calls, `assistant` refuses assistants in
  channels they are not in. Member deliveries, member assistants and
  assistants in direct conversations wait in the paused queues.
- **The log** holds asker, agent, conversation, trigger, hops, grant,
  runtime, host, outcome and cost, never text; a hosted run adds its
  cost to its invocation. Admins read all of it (`listAgentInvocations`),
  an owner their agent's where they read (`listMyAgentInvocations`).
  The asker is forgotten after `AGENT_INVOCATION_RETENTION` and on
  erasure, except under a legal hold; every person column is in the
  export (`agentInvocations` and the rest, `x-personal-data`).
- **What the asker sees.** The badge names the runtime and that a log
  exists; the first use of an external agent, and a new host of its
  webhook, show a notice naming the host. An outside agent gets none of
  the hosted safeguards (taint, confirmations, held answers); its
  answer, like any text the asker did not write, taints a run that
  reads it (Rules no tool checks).
