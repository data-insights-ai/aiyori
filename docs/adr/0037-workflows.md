# 0037 Workflows across channels

## Status

Proposed. Nothing is built. It is decided together with ADR 0038
(channel document and polls) and ADR 0039 (assistant templates), which
use its words. The open questions are at the end.

## Context

Three things start work without a person asking, each with its own
store, round and limits: a channel's event rules (an assistant replies
to a message, a file or a new member), a person's recurring task (their
own assistant, in their direct conversation) and scheduled messages
(once, never repeating). None posts into a channel on a schedule, asks
a person for a yes, waits, branches, calls an outside system or reaches
a second channel. Templates (ADR 0039) and the document's upkeep (ADR
0038) both need such a thing and must not each build one.

## Decision

### Words

| Word | Means |
|---|---|
| workflow | a named definition: one trigger and a list of steps |
| trigger | the event that starts a workflow run |
| step | one thing a run does; it has an id and a typed result |
| workflow run | one execution of one version. Always with "workflow": a "run" alone stays an assistant's (`assistant.runs`) |
| place | a channel or thread a workflow reads or writes |
| owner | the person a workflow acts for; a workspace workflow has none |
| approval | a named person's yes or no that lets a workflow run go on (ADR 0038's words; it confirms nothing by itself) |

"Rule", "task" and "template" keep their meanings.

### What Aiyori keeps

Aiyori is not a system of record for business data (HR, offers,
invoices, accounting). A workflow fetches from the system that owns the
data and writes back to it, through a connector or webhook step with
retries and error handling. Aiyori keeps the conversation, the approval
and the audit. So there is no table, list or variable that outlives a
workflow run, and what a run fetched is deleted with the run's data.

### Module

`internal/modules/workflows`, schema `workflows`, fragment
`api/modules/workflows.yaml`, kill switch `workflows`. It imports the
roots of `assistant`, `memory`, `integrations`, `connectors` and
`reminders` and none of them imports it; `templates` imports it. What
those modules tell it comes as events they emit (`Emits`), never as a
call back. Chat gets one new asking and wake kind, `workflow`.

### Definition

A workflow has a scope, a name, `enabled`, a version number and a
definition: `trigger` and `steps`, each step `{id, kind, …}`. The same
JSON is the API's body, a template's `workflow` part and what an agent
writes. `listWorkflowKinds` returns every trigger and step kind with
the JSON Schema of its fields and results, so the kinds are data: a new
kind adds no field to the contract, and the web editor and an agent
read the same catalog.

**Triggers**

| Kind | Fires on | From |
|---|---|---|
| `schedule` | weekdays and times of day in an IANA time zone, a day of the month, or every N minutes (at least 15). After downtime the missed times fire once, not each | the module's round, by the database's clock |
| `message` | a person's message in a place: words, RE2 pattern, sender, with a file (an event rule's match today) | `message.posted` |
| `quiet` | a place was quiet for a time after at least N new messages of people, with a longest wait (ADR 0038's upkeep) | `message.posted` and the round |
| `member` | a person joins a place, once per person | `member.added` |
| `form` | an answer to a standing form or a press of a button the workflow posted | `interaction.answered` |
| `command` | a person starts it: a slash command the workflow registers, the web app's button or `startWorkflowRun`, with a form for its inputs | `Provides.SlashCommands`, the API |
| `webhook` | an incoming webhook of kind `workflow` | `integrations` emits `webhook.received`; it keeps the body |
| `poll` | a poll in a place closed | `poll.closed` (ADR 0038) |
| `record` | an entry or a document section was confirmed, changed, done, or is overdue by N minutes | `memory` emits `channel-entries.changed`, `channel-document.changed`; the round |

**Steps**

| Kind | Does | Result |
|---|---|---|
| `assistant` | runs an assistant in a place with the step's own instruction, or, in a built-in workflow, with a fixed run kind and its tools (`upkeep`) | the answer's message; fields the step declares |
| `ask` | posts a form or buttons to named people or a group and waits: first answer or everyone's, with a reminder and a deadline | who answered, the action, the values, or `timedOut` |
| `poll` | "ask the channel": a `post` with a poll that waits for `poll.closed` | options, counts, winner or tie |
| `post` | posts a message in a place, a thread of the run, or to a person the trigger names; it may carry buttons, a form or a poll and goes on without waiting | the message |
| `entry` | proposes an entry, a change of one or of a document section (`memory`) | the proposal; confirmed or rejected if the step waits |
| `remind` | sets a reminder for a person the trigger or an entry names | |
| `connector` | calls one tool of a connector with fixed arguments | the tool's result |
| `call` | sends a signed request to an endpoint registered in `integrations` | status and JSON answer |
| `wait` | for a duration or until a time | |
| `condition` | if / otherwise over typed comparisons (equals, contains, greater, empty; and, or) | |
| `repeat` | repeats its steps every N minutes (at least 15) until a button of the run is pressed, an entry of the run is done or a time, at most 200 rounds | |
| `start` | starts another workflow with inputs and may wait for it | its result |

Steps run in order. `condition` and `repeat` hold steps; there are no
parallel branches, scripts or free loops. A step names what happens
when it fails: stop (default), go on, or the steps under `otherwise`.

**Data between steps.** A text field names a value between
double braces, `trigger.x` or `steps.<id>.x`, as a template's
parameter is written; there is no logic in a text. Values are typed
(text, number, yes/no, time, person, place, message, entry, choice).
Two rules hold in code:

- **Data fills text, never targets.** A place, an endpoint, a connector
  tool, a recipient and a workflow to start are written in the
  definition, or are an id the engine itself produced (the trigger's
  message, its author, the new member, an entry's owner, a message an
  earlier step posted). Nothing a model, a webhook, a form or a tool
  result said becomes one.
- **Messages are read, not copied.** A workflow run stores a message's
  id and reads its text through chat's `BodyReader` when a step uses
  it, as the account that acts. An edited text is the new one, a
  deleted or expired one is gone.

Everything a trigger or an earlier step delivers reaches an assistant
as material; only the step's instruction, written by whoever enabled
the version, instructs.

### Who creates, sees and runs

| Scope | Created and changed by | Places | Seen by |
|---|---|---|---|
| `channel` | the channel's owners and admins, as event rules today | that channel; another channel only if the caller manages it too | the channel's members read name, steps and run states; its managers read run data |
| `person` | every member for themselves, where the policy allows; no guests | the channels they read, read only; results go to themselves | only the person, admins included (as reminders) |
| `workspace` | admins | every channel the acting admin manages | admins; each place's members see that it runs there |

`getWorkflowPolicy` and `setWorkflowPolicy` (admins) hold who may
create per scope, which step kinds each scope may use (default: `call`
and `connector` for admins only), and the bounds below.

### Identity

- A channel or workspace workflow acts as **a service account of its
  own**, as an integration does: a member of exactly its places, shown
  as a workflow, through chat's checks like anyone. People see that a
  workflow wrote, not a colleague.
- It **never does more than its owner**. Each step is checked as the
  account and again as the owner at that moment: the owner must still
  manage the place. A version enabled with an API key keeps the key's
  id; each step is checked against its scopes and stops with the key
  (ADR 0009). Enabling in a browser session binds it to the person.
- A person's workflow has no account. It reads as its owner and tells
  only them, as a recurring task does today.
- **When the owner goes**, the workflow pauses as a channel owner's
  webhook does: on `account.disabled`, on `member.removed`, and in a
  round for what those missed. The channel's other owners are told;
  who resumes it becomes its owner. A workspace workflow is the
  workspace's and does not pause with a person; a person's workflow is
  erased with the account.
- **Assistant steps.** The assistant is an enabled member of the place
  and the channel's assistants are not off. Nobody waits on the run, so
  ADR 0031 holds unchanged: it replies, reads, searches and proposes;
  any other writing tool is refused unless a level-3 rule marked "also
  unattended" covers it (the owner's for a person's workflow, the
  organization's otherwise). What must be written is a step of the
  workflow, which a person wrote and can read.
- **A writing `connector` or `call` step** runs under such a trust rule
  or directly after an `ask` step whose card showed the tool and its
  input; that yes is a tool confirmation for this call, once
  (`callHash`). A channel's workflow uses the channel's shared
  connections and those of the organization an admin allowed there, a
  person's their own; a person's sign-in is never used in a channel
  (ADR 0029). `call` reaches only endpoints of `integrations`, which
  keeps secrets, signing, the egress guard (ADR 0013), the delivery log
  and `X-Aiyori-Delivery`.
- **An `entry` step proposes.** It is stored confirmed only when an
  `ask` step of the same run had that item approved by someone who may
  post in the channel, who is `confirmedBy` (ADR 0038).

### Billing

`billing.ResolvePayer` stays the only place that decides. An assistant
step in a channel is paid by the channel side, a person's workflow by
the personal side; the owner is the requester for limits per person.
Assistant steps count against the channel's hourly cap of event rules.
At a cap or a billing refusal the workflow pauses and says why; a
change of key, limit or policy lifts the pause, as for observing. Each
assistant run names its workflow run, so **Keys and usage** sums by
workflow.

### Durable state

No second job engine. A workflow run is a row (version, position,
state, data), each step a row. One River job, `workflows.advance`, on
the module's queue in the api, enqueued in the transaction of what
causes it, locks the run and executes the next step.

- **Once.** The job may run twice; each effect has an id fixed before
  it happens (the message's, the answer's, the delivery's, the
  proposal's), and the receiving service is idempotent on it. A trigger
  starts one run per workflow and event (outbox entry, due time,
  delivery id, `Idempotency-Key`).
- **Waiting holds no process.** A step that waits (an answer, an
  approval, a poll, a delivery, a child, a time) stores what it waits
  for and its deadline and ends the job. The event (`answer.updated`,
  `interaction.answered`, `poll.closed`, the delivery settled, a due
  row claimed with `SKIP LOCKED`) enqueues the next job. Restarts,
  deploys and a switched-off module only delay.
- **Retries.** River retries a failed job with backoff. A step that
  failed for good fails the run, unless it says otherwise;
  `retryWorkflowRun` goes on from it. Model calls run in the work role
  as every answer; connector calls there too; the api needs no new key.
- **Timeouts.** Every wait has a deadline: an approval 7 days by
  default, a run 30 days at most.
- **Retention.** Run data (form values, webhook bodies, tool and call
  results) goes 30 days after the run ended; states, times and costs
  stay as an assistant run's do. Form values and a person's own
  workflows are personal data (export, erasure, ADR 0016); a held
  channel keeps its runs' answers (ADR 0023).

### Versions

Every change of a definition is a new version; an update names the
version it changes (409 otherwise). A workflow run finishes on the
version it started with. Disabling or pausing starts no new run and
lets open ones finish; deleting cancels them and closes their forms. A
version stays readable while a run of it is kept.

### Bounds and abuse

- 20 workflows per channel (event rules count), 20 per person, 30
  steps, 256 KiB of data per run, 60 runs per workflow and hour, 5 at
  once (later ones queue, then are skipped and shown), 20 posts per
  run. Defaults; the policy lowers them.
- **Loops.** A message of a workflow's account or of an assistant
  answering for a workflow fires no `message` or `quiet` trigger. Every
  effect carries its run's depth: an entry it proposed, a form it
  posted and a workflow it started fire at depth + 1, and depth 3 fires
  nothing. A definition that starts itself, directly or around, is
  refused.
- **Fan-out.** A group in `ask` or `post` is at most 50 people
  (`maxAnswerers`); whole-channel mentions only for a workspace
  workflow.
- Five failed runs in a row pause a workflow.

### End-to-end encrypted channels

An encrypted channel is never a place. The server reads no text there
and a workflow's account has no device, so it cannot post, ask, run an
assistant or read a file's name (ADR 0006). The events the server does
see there (a message was posted, a member came) are not triggers
either: they would carry who talks when into another channel.

### Audit and observability

- Audit, by identifiers only: `workflow.created`, `.changed`,
  `.enabled`, `.paused`, `.resumed`, `.deleted`, `workflow.run.started`
  (trigger kind, who or what), `workflow.step.acted` for each post,
  proposal, call and start, `workflow.approval.decided` by the person.
  Assistant runs keep their own entries and name the workflow run.
- `listWorkflowRuns` and `getWorkflowRun`: trigger, each step's state,
  times, error code, cost, links to its messages. A failed or paused
  workflow notifies its owner (channel: its owners), once per cause and
  day. `workflow.changed` and `workflow-run.changed` go to the place's
  or the person's topic; clients refetch.
- Metrics: runs by outcome, step duration, waiting runs, queue age;
  alerts for a stuck queue and a failure rate, generated like the
  others.

### API and MCP

Tag `workflow`: scopes `workflow:read`, `workflow:write`,
`workflow:admin-read`, `workflow:admin-write`; operations of a channel
workflow are `x-channels: true`. `listWorkflowKinds`, `listWorkflows`,
`createWorkflow`, `getWorkflow`, `updateWorkflow`, `deleteWorkflow`,
`validateWorkflow` (the same body as create; stores nothing; returns
every problem, the places, and who pays each assistant step),
`listWorkflowVersions`, `resumeWorkflow`, `startWorkflowRun`,
`listWorkflowRuns`, `getWorkflowRun`, `cancelWorkflowRun`,
`retryWorkflowRun`, the two policy operations. MCP task tools
`list_workflows` and `start_workflow`; the rest through `call_api`.
Assistants get `propose_workflow`: it stores a disabled workflow the
asker reviews and enables.

None needs a browser session, except enabling a version with a writing
`connector` or `call` step that no approval guards: it lets automation
do more on its own, as a trust rule does (ADR 0031).

Compatibility (ADR 0033): all additive. A client ignores a kind it does
not know; the catalog, not the contract's enums, lists them.

### Event rules and recurring tasks become workflows

One engine in the end, in two releases, with an expand-only schema.

1. Workflows ship beside rules and tasks.
2. A release copies each event rule into a one-step workflow with the
   rule's id and marks the rule copied (a new nullable column). The new
   release fires only workflows; a rolled-back release fires the rules
   as before. The operations under `/assistant-event-rules` keep their
   paths, ids and tag `assistant` and are served by the workflows
   module over those workflows, so `assistant` never imports
   `workflows`. A person's recurring task moves the same way. Follow-ups
   an assistant set itself stay tasks.
3. The old operations go in a later breaking minor.

Observe mode is not a workflow.

### Authoring

A form-based list, not a canvas: "When" (the trigger) and "Then" (the
steps) as cards in one column. A step opens as a form built from the
catalog's schema with design-system fields; `condition` and `repeat`
show their steps indented under a heading. Steps move with "Move up"
and "Move down" buttons, values of earlier steps come from a picker,
and `validateWorkflow` marks problems on the field. The run view is the
same list with each step's state. It works at 320 px and with a
keyboard and a screen reader in reading order. A person can also
describe the workflow to an assistant and review the proposal there.
Entries: a channel's settings (replacing Rules), **Settings →
Workflows**, the admins' overview.

### Templates and the channel document

- A template's `workflow` part is this definition with placeholders,
  created through `createWorkflow` as the applier and checked by
  `validateWorkflow`; afterwards it is an ordinary workflow (ADR 0039).
- The document's upkeep is a built-in workflow (`quiet`, then one
  `assistant` step of the run kind `upkeep`): `memory` emits the
  channel's switch, the workflows module keeps the workflow; owners see
  it in the channel's list with the same switch, run history and cost
  as their own workflows and cannot edit its steps (ADR 0038). A
  built-in definition ships in the binary and counts against no bound.
- A vote is a `poll` step, a named person's yes an `ask` step. Both are
  chat's interactions; the engine counts nothing itself.

## Phases

1. **Engine and channel workflows**: module, definition, versions, run
   history, policy; triggers `schedule`, `message`, `member`,
   `command`; steps `assistant`, `post`, `ask`, `wait`, `condition`,
   `entry`, `remind`; the list editor. Enough for the standup, triage
   and onboarding templates.
2. **Outside systems and the document**: `webhook`, `form`, `poll`,
   `record` and `quiet` triggers; `call`, `connector`, `poll`, `repeat`
   steps; upkeep on the engine; a person's workflows.
3. **One engine**: event rules and recurring tasks copied over;
   workspace workflows across channels; `start`; `propose_workflow`.

## Consequences

- Chat gets the asking kind `workflow`; `memory` and `integrations`
  emit events modules can hear; `integrations` gets a webhook kind and
  an endpoint kind for workflows.
- A workflow enabled with an API key stops when the key ends, and every
  key expires. Its owner resumes it in the browser.
- An assistant in a workflow still cannot write on its own. What a
  workflow writes is a step, so a template is longer and readable.
- No loops over a list and no parallel branches: "for each open action
  item" needs a `record` trigger per item or an outside system.
- Answers to a workflow's form are read by its managers; the form says
  so.

## Alternatives

- **A canvas editor**: needs a drag alternative for every move, a
  reading order and reflow at phone width (WCAG 2.2: 2.5.7, 1.3.2,
  1.4.10), and a component the design system lacks, for a list without
  parallel branches.
- **An outside engine (Temporal, n8n) or a second queue**: one more
  service with its own permissions, audit and backups. River and rows
  claimed with `SKIP LOCKED` already carry tasks, reminders and
  deliveries.
- **Workflows act as their creator**: messages would read as typed by a
  colleague, and every workflow would end with a person's account.
- **A service account alone, without the owner's ceiling**: a workflow
  would keep reading a channel its creator was removed from.
- **Let the assistant do the writing with its tools**: a model chooses
  the target; ADR 0031 refuses that where nobody waits.
- **An expression language (CEL) or scripts in steps**: no form can
  edit them, and data could become a target.
- **Cron strings**: no time zone, and no form on a phone.
- **Copying the trigger's text into the run**: a second copy beside
  retention, erasure and holds.
- **A slot through which every module adds kinds**: only five modules
  have steps; imports in one direction are checked by the module graph.
- **Tables or lists for business data**: a system of record by another
  name.
- **Keep event rules beside workflows for good**: two limits, two logs
  and two places owners look for what costs them.
- **Workflows in encrypted channels run by a member's browser**: runs
  only while that browser is open, and with that person's keys.

## Open questions

Each with the recommendation.

1. **May an API key enable a workflow?** Yes, bound to the key and
   stopped with it; only an unguarded writing `connector` or `call`
   step needs a browser session.
2. **Do event rules and recurring tasks become workflows?** Yes, in
   phase 3, once the engine ran a release.
3. **May a person's workflow post in a channel?** No. It tells only its
   owner; a post into a channel is a channel workflow, which its owners
   see.
4. **Who admits a workflow into a channel its owner does not manage?**
   In phases 1 and 2 nobody: the caller manages every place. Later that
   channel's owner adds the workflow's account, as they add an
   assistant.
5. **Is a yes in an `ask` step a tool confirmation for the next
   writing step?** Yes, when its card showed the tool and input, for
   that call, once.
6. **How long is run data kept?** 30 days, then only states and costs.
7. **`call` and `connector` for channel owners?** Off by default; the
   policy opens them per scope.
