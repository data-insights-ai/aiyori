# Workflows

The decision is [ADR 0037](../adr/0037-workflows.md); this page holds how it works and why.

Before workflows, five things started work without a person asking, each
with its own store, round and limits: a channel's event rules (an assistant replies
to a message, a file or a new member), a person's recurring task (their
own assistant, in their direct conversation), scheduled messages
(once, never repeating), and integrations: incoming webhooks that post
what an outside system sends, outgoing webhooks and slash commands that
call one. None posted into a channel on a schedule, asked a person for
a yes, waited, branched, called an outside system or reached a second
channel. Templates and the document's upkeep both need such a thing and
must not each build one.

Built: the engine with its definition, versions, run history, policy,
limits and autonomy; channel, workspace (by label) and a person's own
workflows; the triggers `schedule`, `message`, `member`, `command`,
`webhook`, `recordChanged`, `quiet`, `form` and `poll`; the steps `agent`,
`post`, `tell`, `ask`, `poll`, `wait`, `condition`, `parallel`, `repeat`, `start`,
`record`, `document`, `remind`, `call`, `connector` and `dataset`; the
builder; a channel's upkeep; workflows an assistant proposes; and
integrations, event rules and recurring tasks as workflows, copied by the
upgrade.

## Words

| Word | Means |
|---|---|
| workflow | a named definition: one trigger and a list of steps |
| trigger | the event that starts a workflow run |
| step | one thing a run does; it has an id and a typed result |
| workflow run | one execution of one version. Always with "workflow": a "run" alone stays an assistant's (`assistant.runs`) |
| place | a channel or thread a workflow reads or writes |
| label | a name admins define and a channel's owners put on their channel ("customer", "project"); a setting of the conversation in chat |
| owner | the person a workflow acts for; a workspace workflow has none |
| approval | a named person's yes or no that lets a workflow run go on ([Record, documents and polls](../explanation/documents-and-polls.md)'s words; it confirms nothing by itself) |
| autonomy | whether automation's changes count at once (`act`) or wait for a person (`propose`) |

"Rule", "task" and "template" keep their meanings.

## What Aiyori keeps

Aiyori is not a system of record for business data (HR, offers,
invoices, accounting). A workflow fetches from the system that owns the
data and writes back to it, through a connector or webhook step with
retries and error handling. Aiyori keeps the conversation, the approval
and the audit. So there is no table, list or variable that outlives a
workflow run, and what a run fetched is deleted with the run's data.

## Module

A module `workflows`: its schema, contract fragment and kill switch
have its name. It imports the
roots of `assistant`, `memory`, `documents`, `integrations`, `connectors` and
`reminders` and none of them imports it; `templates` imports it. What
those modules tell it comes as events they emit (`Emits`), never as a
call back. Chat gets one new asking and wake kind, `workflow`.

## Definition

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
| `schedule` | weekdays and times of day in an IANA time zone, a day of the month, or every N minutes. After downtime the missed times fire once, not each. A time the clocks skip fires as much later as they skip | the module's round, by the database's clock |
| `message` | a person's message in a place: whole words or phrases, RE2 pattern, sender, with a file (as an event rule matches), outside a thread, without the mention of an agent, to which the message is left. A release before these last two ignores them and fires on every message | `message.posted` |
| `quiet` | a place was quiet for `quietMinutes` after at least `minMessages` new messages of people, and at the latest `maxWaitMinutes` after the first of them: a channel that is never quiet still fires then. The workflow's owner sets the three (defaults 10 minutes, 5 messages, 2 hours; [Record, documents and polls](../explanation/documents-and-polls.md)'s upkeep) | `message.posted` and the round |
| `member` | a person joins a place, once per person | `member.added` |
| `form` | an answer to the standing form the workflow keeps in its place, once per person, or a press of a button a `post` step of it posted. The round posts a form that is missing, one retention removed too; one a person deleted pauses the workflow (`formDeleted`) | `interaction.answered` |
| `command` | a person starts it in the workflow's own channel: a slash command the workflow registers there, the web app's button or `startWorkflowRun`, with a form for its inputs. Its place is always that channel, so a run starts only where the owner's rights were checked, and a key limited to channels starts only a workflow whose every place is one of them | `Provides.SlashCommands`, the API |
| `webhook` | a POST to the workflow's own URL, which holds a secret token (stored as SHA-256, shown once, rotatable); the body's JSON fields are values of the run, as text, never targets. A channel's workflow may let a `post` of the webhook's message show under the `username` and `icon_emoji` the body names (`overrides`), as an incoming webhook did; it posts as the workflow's own account, which stays beside it. A person's own may not: it posts as them | `integrations` emits `webhook.received`; it keeps the body for the run |
| `poll` | a poll in a place closed | `poll.closed` ([Record, documents and polls](../explanation/documents-and-polls.md)) |
| `recordChanged` | an entry of the record was written, changed, confirmed or done, or is overdue by N minutes; or a document of the place got an update | `memory` emits `channel-entries.changed`, `documents` emits `document.saved` ([Record, documents and polls](../explanation/documents-and-polls.md)); the round |

**Steps**

| Kind | Does | Result |
|---|---|---|
| `agent` | asks an agent (ADR 0040) in a place with the step's own instruction: a hosted one, or one that [runs outside](#an-agent-that-runs-outside), which it waits for up to `deadlineMinutes`; or, in a built-in workflow, with a fixed run kind and its tools (`upkeep`). In a person's own workflow it may also read a channel beside its place (`reads`), as the person may read it when it runs, as a recurring task read one: its name and its newest messages with the replies in their threads, up to half of what the run may send, and whether older ones were left out; no other workflow may, as it would hand what one person reads to whoever manages it | the answer's message; fields the step declares |
| `ask` | posts a form or buttons to named people or a group and waits: first answer or everyone's, with a reminder and a deadline; who can no longer read the place is not waited for | who answered, the action, the values, or `timedOut` |
| `poll` | "ask the channel": a `post` with a poll that waits for `poll.closed` | options, counts, winner or tie |
| `post` | posts a message in a place or a thread of the run, at the top where that thread's first message is gone; its text, buttons and form are written in the step or are the message a `webhook` trigger's body describes in today's incoming webhook payload; the answers to its buttons and form may go to a URL written in the step, sent as a `call` sends; it may carry a poll and goes on without waiting | the message |
| `tell` | writes to the person who typed the run's command or answered its form, alone: a direct message from the workflow's own account (from the person, in a person's own workflow). The check refuses it with any other trigger and, in a command that works everywhere, before the `post` that answers it, as only that answers the request; the step fails when another workflow, an agent or a service account started the run, or when the person no longer reads its channel. A kind of its own and no field of `post`, so that a release that does not know it fails the step and never posts the text in the channel | |
| `record` | writes an entry of the channel's record (a decision, an open question or an action item) or a change of one (`memory`), in effect or as a proposal by the autonomy that applies | the entry, or the proposal and, if the step waits, accepted or rejected; at the step's deadline neither, and the proposal stays open for people to decide |
| `document` | creates a document in a place, or edits one as `documents`' `editDocumentBlocks` does, where the server writes the commit: its text goes to the end, or under a heading in place of what stands there up to the next heading of its level (a writer of a step knows no block of a text that changes). The document is one the trigger or an earlier step gave, or the place's channel document, opened if it has none; no id written in the step. Creating one is the owner's right: where managers alone create documents, a writer who is none gets the problem `documentsNotAllowed`, a step whose owner lost the right fails, and a workspace workflow, which admins write, may. In effect or as a suggestion by the autonomy that applies | the document, its message and title, whether it is in effect |
| `dataset` | writes a row, or one for each object of a JSON list, into the data set its step names, from the results of steps before it; not in a workspace workflow, which has no owner ([Data sets](../explanation/data-sets.md)) | how many rows |
| `remind` | sets a reminder for a person the trigger or an entry names | |
| `connector` | calls one tool of a connector; the connector and the tool are written in the step, data fills the inputs alone | the tool's answer and, when it is a JSON object, its fields |
| `call` | sends a signed request to the URL written in the step, with the workflow's signing secret (derived from `INTEGRATION_KEY`, the workflow's id and a stored generation that rotating counts up) and, if the receiver wants one, a bearer token sealed to that URL; a body of fields, or the trigger's event in the payload outgoing webhooks and slash commands send today. A host admins listed as internal only from a channel's workflow an admin owns or a workspace workflow, never a person's own. Retries as deliveries do | status and JSON answer |
| `wait` | for a duration or until a time | |
| `condition` | if / otherwise over typed comparisons (equals, contains, greater, empty; and, or) | |
| `parallel` | runs up to 5 branches of steps side by side and joins them: when `all` ended, when `any` did, or when `n` of them did. The join cancels the branches still open and closes their forms | each branch's results; which branches ended |
| `repeat` | repeats its steps every N minutes until a button of the run is pressed, an entry of the run is done or a time, at most 200 rounds; a button counts for the `post` step's message it names, and a new round closes those the last one posted; ended without a press, it closes the button it waited for, unless another `repeat` still may wait for it | how many rounds, what ended it, who pressed |
| `start` | starts another workflow whose trigger is a command, as the workflow's owner may start it, with a text, and may wait for its end. It runs one level deeper, so workflows that start each other end at the policy's depth; a save refuses one that would start itself again | how it ended, or that the wait timed out |

Steps run in order. `condition`, `parallel` and `repeat` hold steps,
also each other, four levels deep; there are no scripts and no loop
over a list. A branch reads the results of steps before the `parallel`
and its own; steps after the join read every ended branch's. A step
names what happens when it fails: stop (default), go on, or the steps
under `otherwise`.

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

## Who creates, sees and runs

A workflow may do exactly what its owner may do, wherever the owner
may do it: read where they read, post where they post, manage what
they manage. There is no admission per channel and no boundary of the
workflows' own. Admins narrow by policy; nothing needs an admin to
widen it.

| Scope | Created and changed by | Belongs to | Seen by |
|---|---|---|---|
| `channel` | the channel's owners and admins, as its event rules | the channel: its side pays for its runs, it is listed there | the channel's members read name, steps and run states; its managers read run data; where a run fills a `chosen` data set, only those of them who are chosen ([Data sets](../explanation/data-sets.md)) |
| `person` | every account for itself | the person | only the person, admins included (as reminders); what it posts is seen where it is posted |
| `workspace` | admins | the workspace | admins; each place's members see that it runs there |

A channel's workflow is not held to its channel: it reads and writes
every place its owner may, so "a request in #support becomes an action
item in #team" is one workflow.

`getWorkflowPolicy` and `setWorkflowPolicy` (admins alone, each
change from the version it read) narrow: who may create per scope, which
step kinds each scope may use, the limits below and the retention of run
data. The default policy narrows nothing. Whoever writes a workflow reads
what applies to it in `validateWorkflow` (`allowed`: who may create, the step kinds
and the limits, never the ceilings or who set them); a step of a kind the
policy no longer allows fails its run and pauses the workflow
(`stepNotAllowed`).

## Proposed by an assistant

Asked for something that should happen on its own, an assistant writes
the workflow with `propose_workflow`. What it stores is a **draft**, not
a disabled workflow: a row apart (`workflows.drafts`), which no trigger,
command, count, list of a channel's readers, admins' overview or earlier
release meets. So nothing a draft names runs or is called, whatever a
later change of the engine reads.

- **Whose it is.** It belongs to the person who asked. Nobody else reads,
  changes or deletes it: not the channel's owners, not an admin, not the
  assistant that wrote it. The person finds it in their list of the
  channel's workflows or of their own, and in **Waiting for you**.
- **What may be proposed.** A `channel` or `person` workflow the person
  may create at that moment, checked in full as `createWorkflow` does;
  the assistant gets every problem with its path and corrects it. Where
  others read the answer it gets only what the text itself has wrong, or
  that it holds too much the person did not write;
  that a place, workflow, connector, right or limit of the person's
  stood against it is one sentence that names none. No
  workspace workflow: that is an admin's decision for every channel. And
  no channel upkeep, which a person switches on. A draft holds no yes to
  a connector's calls either: only enabling it in a browser session
  gives one, where the trust policy lets it (Autonomy).
- **Who may propose.** An assistant answering a person who waits. Not a
  workflow's step, an event rule, a follow-up, a visitor or a guest's
  run: there nobody asked for it. The call asks no yes and holds no
  answer, since the draft itself is what the person decides.
- **What the person sees.** The builder shows who proposed it, every
  step with what it does and whom and what it reaches by name, and what
  the person did not write, each at its field and with where the
  assistant read it: URLs and mentions, the places, agents, workflows,
  connectors and data sets a step names, and what it tells a connector's
  tool or a workflow it starts, where a recipient may look like nothing
  (a channel id of a chat system, a phone number, a host alone). A step
  inside another says which one. The workflow's own channel is
  marked too, at every step that acts there without naming a place. This
  conversation and the proposing agent need no mark. A value that a run
  fills in, such as a recipient taken from an agent step's answer, stands
  there as its reference and has no mark: read what the step before it is
  told.
- **What vouches for a value.** Only a message the person wrote
  themselves, read again, that holds it: not the words they quoted, not
  what a workflow posted as them, and with an API key nothing, since a
  program may have posted under their name. Asked in the browser, a
  message a program posted earlier with the person's own key does vouch,
  as a message does not say that a key posted it. A URL a step calls is
  compared whole. An address nobody here wrote is text, never a link. A
  draft with 50 such values or more is refused, as the rest would stand
  unmarked.
- **Enabling** is `updateWorkflow` with `enabled: true` and the version
  the person saw. It checks the draft and the person's rights as they are
  then, takes the draft and stores the workflow at version 1 in one
  transaction, and counts as writing the version: in a browser session it
  confirms the version's calls, with a key they wait for that
  (Autonomy).
- **How long.** 20 drafts wait for one person at most, each for 30 days.
  An account that is disabled leaves its drafts to that; erasure deletes
  them, and a proposer who is erased is no longer named. The person's
  export holds them.

`createWorkflow` with `draft: true` stores one through the API, and the
MCP tool `propose_workflow` calls it: an agent outside proposes to the
person whose key it uses.

## A label as a place

A workspace workflow's place is always a label: "every channel with
label X", so every run belongs to one channel and one definition serves every customer channel or every
project channel.

- **Labels are chat's.** Admins manage the set of labels; a channel's
  owners put them on their channel, as does a template's `channel` part
  ([Templates](../explanation/templates.md)). Putting a label on is the owners' act, and by it the
  workspace's workflows that name the label reach the channel.
- **Everything is per channel.** The trigger fires in each labelled
  channel by itself, and a workflow run belongs to one channel: "the
  place" in its steps is that channel. A `schedule` starts one run per
  channel, spread over the queue.
- **Joining and leaving need no edit.** A channel that gets the label
  is served from then on, one that loses it starts no new run; its open
  runs finish. The channel's list of workflows shows the workflow and
  the label that brought it, and its owners see its runs there.
- **Limits, billing and autonomy are each channel's.** The limits on
  runs count per channel, with that channel's owners' values. An
  `agent` step is paid by the channel side of the run's channel
  (`billing.ResolvePayer`), and a billing refusal pauses the workflow
  in that channel only. Each run follows the autonomy of its channel,
  unless the workflow itself says `propose`.
- **An encrypted channel is never a place**, labelled or not.

## Identity

- A channel or workspace workflow acts as **an account of its
  own**, shown as a workflow, so people see that a workflow wrote and
  not a colleague. Chat checks each step as the owner at that moment
  (may they post there), and the account then posts as itself, as
  identity authenticates it at that moment (a disabled account posts
  nothing: the run fails as `accountLost` and the workflow pauses;
  enabling the workflow is refused with 409 until an admin enables the
  account again, since a new account would get around the admin's
  decision),
  through chat's own checks like an incoming webhook's account: the
  owner adds it to a place the first time it posts there, which the
  members see. Decided for this reason: an access of chat's own for an
  account that is no member would be a second path past chat's
  membership checks. The owner's check comes first on every step, so
  the account never posts where the owner may not.
- **A workflow's account holds no key and no OAuth grant, ever.**
  Identity marks it keyless when the module creates it: issuing it a
  key is refused, an admin's included, and a key or grant of it that
  exists anyway (written by an earlier release, or past this check)
  authenticates nothing, as a request or through `PrincipalOf`. No
  outgoing webhook is set, read or deleted for it, an admin's neither,
  and none delivers what reaches it: identity does not hand it to the
  integrations module as an external agent. It has no session, no
  owner who could use it as their own, and no export of its own. Only
  the workflows module acts as it, without a key. So its memberships
  let nobody read or post through it. It leaves a place when its owner
  loses that place, and every place, disabled, when its workflow is
  deleted, in a job enqueued in the delete's transaction and retried
  until done.
- **An integration's account becomes its workflow's** (Integrations
  become workflows) and with it keyless: a key an admin issued to an
  incoming webhook's account authenticates nothing from 0.5.0 on, so no
  key reaches the places a workflow's account joined.
- **A person's workflow acts as the person**, wherever they may post,
  and every effect is marked as automation on their behalf ("for Ann,
  by workflow X").
- **An API key writes and enables a workflow like a session**, within
  its scopes at that call. The workflow then is its owner's, not the
  key's: it runs on when the key expires or is revoked.
- **It pauses only when its owner loses the rights or leaves**, as a
  channel owner's webhook does: on `account.disabled`, on
  `member.removed`, and in a round for what those missed. A step whose
  place the owner no longer reaches fails that run and pauses the
  workflow. The channel's other owners are told; who resumes it (enables
  it again, `updateWorkflow`) becomes its owner. A workspace workflow acts within what admins may do and
  does not pause with a person; a person's workflow is erased with the
  account.
- **Who writes a version or enables a channel's or a person's workflow
  owns it.** A version is checked against its writer's rights, and the
  workflow acts with them from then on; renaming or disabling leaves the
  owner. A manager who is not the owner can stop a workflow but never
  make it act with rights that are not their own. A workspace workflow
  keeps no owner; the admin who wrote or enabled the version is the one
  whose confirmations count.

## Autonomy

Automation acts directly where the effect is reversible, visible and
attributed. A message a workflow posts and an entry or document change
it writes are marked "by workflow X" (or "for Ann, by workflow X"),
tell the people concerned, and whoever may post in the channel edits or
undoes them, from the item itself.

- **A setting per channel and per workflow**: `act` (act and notify,
  the default) or `propose`. The channel's is a setting of the
  conversation in chat, which `memory`, `documents`, `assistant` and
  `workflows` read ([Record, documents and polls](../explanation/documents-and-polls.md)): its owners choose, admins set the
  workspace's default. A workflow's own is set by its managers;
  `propose` on either wins. Under `propose` a `record` step writes a
  proposal and a `document` step a suggestion, which a person accepts,
  and a `dataset` step waits before its first write until someone who may
  read the data set accepts it, again after its target or columns change;
  a message is posted either way, since it is how a proposal reaches
  people. Under `act` too, an entry or a document change from foreign
  input is a proposal, as [Record, documents and polls](../explanation/documents-and-polls.md) defines it ("Foreign input does not
  act unseen").
- **An approval is needed only for what cannot be undone or leaves
  Aiyori.** [Trust rules](../explanation/trust-rules.md)'s guarded actions (a payment, a permanent
  deletion, sharing to the public or outside the organization,
  credentials) in a `connector` step run only after a yes to that very
  call: the step posts a message in its place that shows the tool, the
  input as it goes out, hidden characters by their code point, the account
  it uses and the mail addresses it reaches, and waits (7
  days unless it says otherwise). Only the yes of the person whose rights
  act now counts: the workflow's owner, for a workspace workflow the admin
  who enabled the version and still is one; nobody else can press, and a
  new owner is asked with a message of their own. Where not everyone in the place may read what the run
  holds, the message names no value and leads to the run
  ([Data sets](../explanation/data-sets.md), "Who sees it"). An input no
  message can show fails the step. A run that ends or drops the step's branch withdraws
  a call that has not gone out. The yes is bound to what the
  message showed (the call's digest): a call whose recipients or guard
  changed since does not go out and asks anew. The step fails on a no or
  no answer. Guarded, too, is a call whose destination a value of the run
  filled or whose recipients nobody knows (a reply's thread the provider
  could not name), and any writing call of a remote connector with a filled
  input, since a remote server does not say which input is a destination.
- **`call` and `connector` are open to whoever may create that
  integration or use that connection.** A `call` sends to the URL
  written in its step, never one a value names; `integrations` keeps an
  endpoint row per URL, made when the step first sends, with its secrets,
  signing, the egress guard (ADR 0013), the delivery log and
  `X-Aiyori-Delivery`. Whoever may write the workflow may call a public
  https URL from it, as an outgoing webhook sends without asking; a host
  admins listed as internal only a workspace workflow or a channel's one
  an admin owns, never a person's own, checked at save and at sending. A `connector` step uses
  the connections its owner may use: a channel's workflow the channel's
  shared ones and the organization's an admin allowed there, a person's
  workflow the person's own, also when it posts the result in a
  channel, because the person wrote that step ([Connectors](../explanation/connectors.md)'s rule is for
  runs others start).
- **A writing `connector` step is a standing yes** for one tool and
  the targets written in the step, the same as a level-3 trust rule
  marked "also unattended" ([Trust rules](../explanation/trust-rules.md)), revoked with the workflow.
  It is held to the organization's caps: it counts only where
  `setAgentTrustPolicy` allows level 3 and unattended use for the tool's
  group and, with mail kept inside, for its recipients; otherwise the step
  asks its owner for each call, as for a guarded one. A tool that does not
  say that it only reads counts as writing. A `call` step sends data out of Aiyori and is
  a standing yes for its endpoint the same way. Both are given in a
  browser session: enabled with an API key, a version with such a step
  asks its owner once and waits until they confirmed it in the
  browser; for a workspace workflow, the admin who enabled the version. They
  confirm the version they saw; one saved meanwhile is refused. A version
  replaced before its yes gets none any more: its request goes, and its
  runs are canceled at the call. Decided for
  this reason: what spends money or acts permanently without asking
  needs one real sign-in, and a leaked key must not grant itself a
  standing pass that outlives its revocation (ADR 0009, [Trust rules](../explanation/trust-rules.md)). Nothing else in a workflow needs
  a session.
- **`agent` steps keep [Trust rules](../explanation/trust-rules.md) as it is.** The assistant may be
  asked by the owner in that place and the channel's assistants are not
  off. Nobody waits on the run: it replies, reads, searches and makes
  the writes inside the conversation every answer may make without
  asking (entries, and documents by [Record, documents and polls](../explanation/documents-and-polls.md)); another writing tool runs
  under a trust rule marked "also unattended" (the owner's, or the
  organization's) and is refused otherwise. So does a call that sends
  out, a connector's reading one included, once the step holds what a
  trigger or an earlier step delivered: others may have written it.
  What a workflow must write beyond that is a step, which a person wrote and can read.

### An agent that runs outside

An `agent` step may also ask an agent of runtime `external`. It is asked
as a mention asks it ([Agents](../explanation/agents.md#a-workflow-s-step)), not run:

- **The question is a message.** The step posts its instruction
  in its place and thread, mentioning the agent, as the
  workflow's account (as the person, in a person's own workflow). Everyone
  in the place reads it, and the run's history links to it. A question
  longer than a message fails the step as `inputTooLong`.
- **A command's thread is the run's.** Typed in a thread, a channel's or
  workspace's command keeps its first message with the run
  (`command.threadRootId`): the step asks there, and an agent that is a
  member reads that thread before the question; one that is none reads what
  its grant allows ([The context grant](agents.md#the-context-grant)).
- **What was typed shows.** The run keeps a command a person typed, with
  the workflow's name then, unless its answer is for them alone; a start
  by the button, the API or an agent types none. The first agent step that
  asks there keeps who typed what on its message (`command`):
  clients show the command as that person's, with the question the step
  put folded under it. An assistant's answer shows the command above it.
  The author stays the workflow's account or the assistant, and another
  channel's message never shows it, since nobody saw it typed there. The words go
  with that message, not with the person, as a deleted person's messages
  stay; their data export holds them, and a hold on the person keeps them
  with the run.
- **Each answer reaches its question.** In a thread that holds another
  question to the agent, open or never answered, the step asks at the top
  of the channel instead, which starts a thread of its own; where the owner
  may only reply in threads it waits until the thread is free. At the top of a
  direct conversation it waits until no question is open there. Once asked, a
  question is not asked again, also when its message or its thread's first
  message is gone: the step waits for the answer until its deadline. Only a
  question a person deletes ends the step. An agent
  may also name the call by its `replyId`, which counts anywhere.
- **The owner asks.** The rules of a mention decide for the workflow's
  owner (a workspace workflow's: its account) whether the agent may be asked
  there, member or not: switches, grants, askers, caps, the chain of
  agents. A member that leaves the place while the step waits is missed
  within 10 minutes. Not allowed, nothing is posted and the run fails as `agentNotMember`,
  which pauses the workflow, as for a hosted agent. A cap fails the step as
  `agentLimit`, an agent that cannot be reached as `agentUnreachable`.
- **Values stay apart from the instruction**, as for a hosted agent. The
  instruction goes out with a note in place of each reference: its value is
  below, or there is none. The values follow in one marked block of JSON (`chat/stepask`).
  JSON keeps a value on its own line and writes `<` as an escape, so no
  value closes or imitates the block, or mentions anyone. The webhook of a
  member gets both read apart too (`ask`). Aiyori can mark material, not
  make an agent outside respect it: its operator must
  ([Build an agent](../how-to/build-an-agent.md#answer-a-workflow)).
- **It waits up to a day**, or the step's `deadlineMinutes`: at least 5
  minutes and at most 7 days, for everyone, as the agent's read handle
  lives as long. Without an answer by then the step fails as `agentTimedOut`, and
  `onFailure` says what the run does then, as for any step. A retry asks
  again, in a new message.
- **The call ends with the wait.** A deadline, a cancel or any other end of
  the run closes it. A late answer of a member stays a message in the
  conversation, one of an agent that is no member is refused; neither
  resumes a run.
- **The answer is material.** The step gives the answer's message
  (`message`, `text`), written by a service account: later steps, an
  agent's among them, treat it as what others wrote, never as an
  instruction. It stands beside no trust rule, as the agent holds no
  tool of Aiyori's.

A channel's upkeep asks hosted agents only.
Nobody pays for such a step in Aiyori; it counts toward the caps on calls
of agents where the agent is no member. `reads` does not apply to it.

## Billing

`billing.ResolvePayer` stays the only place that decides. The run's
channel pays: an `agent` step of a channel's workflow is paid by
that channel's side, of a workspace workflow by the side of the
labelled channel the run belongs to, whichever place the step acts in;
a person's workflow by the personal side. The owner is the requester
for limits per person; a workspace workflow has none, and only the
channel's limits count. A step that asks an agent outside has no payer.
The others count against the run's
channel's hourly cap of event rules.
At a spending limit or a billing refusal the workflow pauses and says
why; whoever changed the key, limit or policy resumes it. The hour's
runs come back by themselves: a run past them fails (`agentLimit`),
which counts toward no pause, and the workflow stays enabled. Each
assistant run names its workflow run, so **Keys and usage** sums by
workflow.

## Durable state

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
  outside agent's message, an approval, a poll, a `record` step's proposal, a delivery, a child, a
  time) stores what it waits for and its deadline and ends the job. The
  event (`answer.updated`, `message.posted`, `interaction.answered`, `poll.closed`, the
  proposal accepted or rejected, the delivery settled, a due
  row claimed with `SKIP LOCKED`) enqueues the next job. Restarts,
  deploys and a switched-off module only delay.
- **Retries.** River retries a failed job with backoff. A step that
  failed for good fails the run, unless it says otherwise;
  `retryWorkflowRun` goes on from it. Model calls run in the work role
  as every answer, remote connector calls there too, built-in connector
  calls in the api as an answer's do ([Connectors](../explanation/connectors.md)); the api needs no
  new key.
- **Branches.** A run has one position per open branch. The job locks
  the run, so branches advance one step at a time while their waits
  overlap; the join is decided under the same lock.
- **Timeouts.** Every wait has a deadline the step sets: an approval 7
  days, an agent outside a day and a run 30 days unless set otherwise.
- **Retention.** Run data (form values, webhook bodies, tool and call
  results) follows the retention of the channel the run belongs to (a
  labelled workspace workflow's run belongs to its channel); a run of a
  person's workflow follows the workspace's default; a connector call
  keeps its input and answer only until its step has the answer;
  an admin sets another period for workflows, a channel's owners one
  within it, and the shorter period empties the data. States, times and costs stay as an assistant run's do. Form values and a person's own
  workflows are personal data (export, erasure, ADR 0016); a held
  channel keeps its runs' answers ([Legal holds and eDiscovery](../explanation/legal-holds.md)).

## Versions

Every change of a definition is a new version; an update names the
version it changes (409 otherwise). A workflow run finishes on the
version it started with. Disabling or pausing starts no new run and
lets open ones finish; deleting cancels them and closes their forms. A
version stays readable while a run of it is kept.

## Limits

Every limit is a default. Admins change it for the workspace in the
policy, a channel's owners for their channel within the workspace's
value, and the operator sets a ceiling in the configuration
(`WORKFLOWS_MAX_*`) that no policy passes; the ceilings protect the
server, not people from their own workflows. The shortest interval of
`schedule` and `repeat` has a floor instead (`WORKFLOWS_MIN_INTERVAL_MINUTES`),
which no policy goes below: a shorter interval fires more often, so the
server is protected by its lower bound, not its upper one.

| Limit | Default |
|---|---|
| workflows per channel (event rules count), per person | 50 |
| steps per definition; branches per `parallel` | 100; 5 |
| runs of one workflow per hour; at once (later ones queue, then are skipped and shown) | 120; 10 |
| shortest interval of `schedule` and `repeat` | 5 minutes |
| data per run | 1 MiB |
| failed runs in a row before the workflow pauses | 5 |
| depth of what runs cause | 3 |
| drafts that wait for one person; days each waits (fixed) | 20; 30 |

- **Loops** are the one thing limits cannot be configured away from.
  A message of a workflow, or of an assistant answering for one, fires
  no `message` or `quiet` trigger of the same workflow. Every effect
  carries its run's depth: an entry it wrote, a document it changed, a
  form it posted, a message another workflow hears and a workflow it
  started fire at depth + 1, and past the depth limit nothing fires.
  What an assistant writes as it answers the run, in its step or because
  a message of the run mentions it, is such an effect too; only an entry or
  a poll of a follow-up it set itself starts afresh. A definition that
  starts itself, directly or around, is refused.
- Whom a step may address is the owner's right: a group, a whole
  channel where the owner may mention it. An `ask` is held to chat's
  50 answerers.

## End-to-end encrypted channels

An encrypted channel is never a place. The server reads no text there
and a workflow's account has no device, so it cannot post, ask, run an
assistant or read a file's name (ADR 0006). The events the server does
see there (a message was posted, a member came) are not triggers
either: they would carry who talks when out of the channel.

## Audit and observability

- Audit, by identifiers only: `workflow.created`, `.changed`,
  `.enabled` (resuming a paused workflow is enabling it), `.paused`,
  `.deleted`, `workflow_run.started`
  (trigger kind, who or what), `workflow_run.canceled`, `workflow_run.retried`,
  `workflow_step.acted` for each post,
  proposal, call and start, `workflow.approval.decided` by the person,
  `workflow_policy.updated` by the admin and the key they used,
  `workflow_limits.updated` by a channel's owner or an admin and the key
  they used.
  Assistant runs keep their own entries and name the workflow run.
- `listWorkflowRuns` and `getWorkflowRun`: trigger, each step's state,
  times, error code, the message a step posted (`messageId`) and, for
  the channel's owners and admins only, what its `agent` steps cost
  (`costUsd`, which the assistant module hands on through the core). A
  workflow the engine paused says why (`pausedReason`) until a person
  enables or disables it; enabling it again resumes it. A failed or
  paused workflow notifies its owner, once per cause and day; one paused
  because its owner is lost also the channel's other owners. `workflow.changed` and `workflow_run.changed` go to the
  place's or the person's topic, `workflow_overview.changed` without ids
  to every admin; clients refetch.
- Metrics: runs by outcome, step duration, waiting runs, queue age;
  alerts for a stuck queue and a failure rate, generated like the
  others.

## API and MCP

Tag `workflow`: scopes `workflow:read`, `workflow:write`,
`workflow:admin-read`, `workflow:admin-write`. The operations are
`x-channels: true`: a key limited to channels writes and reads only
workflows whose every place is one of its channels, and of
them only the versions and runs whose own version stays within them.
`listWorkflowKinds`, `listWorkflows` (without `channelId` the admins'
overview: the workflows of every channel the admin reads, none of an
end-to-end encrypted one, with an opaque cursor sealed to the admin;
refused to a key limited to channels),
`createWorkflow`, `getWorkflow`, `updateWorkflow`, `deleteWorkflow`,
`validateWorkflow` (the same body as create; stores nothing; a place,
person or assistant may be an example value marked as one,
`{"example": "<label>"}`, which is checked for its form only and listed
with its type, so a shipped template is tested without a workspace;
`createWorkflow` and `updateWorkflow` refuse it, since a stored workflow
acts; returns every problem, the places, who pays each `agent` step, and what the policy allows),
`listWorkflowVersions`, `startWorkflowRun`,
`listWorkflowRuns`, `getWorkflowRun`, `cancelWorkflowRun`,
`retryWorkflowRun`, `getChannelWorkflowLimits` (the channel's members)
and `setChannelWorkflowLimits` (its owners and admins), and
`getWorkflowPolicy` and `setWorkflowPolicy` (admins only, not
`x-channels`). MCP task tools
`list_workflows` and `start_workflow`; the rest through `call_api`.
`propose_workflow` stores a draft (Proposed by an assistant); a hosted
assistant has it too, with `workflow_kinds` for the fields of each kind.

None needs a browser session; only the standing yes of a writing
`connector` step or a `call` step does (Autonomy).

Compatibility (ADR 0033): a client ignores a kind it does not know; the
catalog, not the contract's enums, lists them. Workflows ship in
0.5.0 together with that minor's breaks (ADR 0040, Compatibility): the
operations of integrations, event rules and recurring tasks go (below).

## Integrations, event rules and recurring tasks become workflows

One engine, from 0.5.0 on. The upgrade copies each of them into a
workflow, by itself, with no step of the operator's:

| Today | Becomes |
|---|---|
| incoming webhook | `webhook` (the same URL and token) → `post` of the payload as today, its answers to the action URL |
| outgoing webhook | `message` (its channel, words and pattern) → `call` with today's payload and signature → `post` of an answer in the thread |
| slash command | a workspace workflow: `command` (the same name and hint) that works `everywhere` → `call` with today's payload → `answer` in the caller's thread or for the caller alone |
| event rule `message`, `file`, `member` | that trigger → `agent` |
| event rule `question`, `actionItem` | `recordChanged` (overdue after its minutes) → `remind` |
| recurring task | a person's workflow: `schedule` → `agent` in their direct conversation |

- **Nothing outside notices.** URLs, tokens, payloads and signatures
  stay: a signing secret is still derived from `INTEGRATION_KEY` and the
  integration's own salt, whose row the workflow keeps using.
- **Who it acts for.** A webhook becomes a channel workflow owned by
  its creator, and pauses as that webhook paused; one an admin made may
  call internal hosts. A slash command becomes a workspace workflow,
  with no owner, managed by any current admin; its calls are confirmed
  by the upgrade (`ByUpgrade`), as they ran before it. A recurring task
  is the person's own workflow: its agent answers in their direct
  conversation and reads the channel the task read (`reads`). One an
  agent set without its person's yes, or set with an API key, is copied
  paused (`review`) and waits in its person's Waiting for you until they
  check it.
- **The limits stay.** A copy keeps its source's limits as its own
  (`copy_limits`): an incoming webhook 60 posts a minute, no runs per
  hour, no pause after failed runs, bodies up to 256 KiB. The first
  version someone writes brings the workflow policy.
- **Rollback widens nothing.** The migrations expand only: new rows; nullable
  or defaulted columns that mark an integration, rule or task as copied,
  keep a copied command's visibility (`copied_visibility`) and a copy's
  limits (`copy_limits`); checks widened `NOT VALID` and validated
  apart. From 0.5.0 on only workflows fire; the release before ignores
  the columns and fires its own rows. So that it fires nothing 0.5.0 stopped
  and lets in no one 0.5.0 shut out, the upgrade revokes every key and
  grant of an integration's account in the form v0.4.9 honours
  (`revoked_at`), and rotating, disabling or deleting a copied workflow
  writes the same to its integration's, rule's or task's row (token
  hash, paused, deleted). A copied workflow's `webhook` trigger and
  `call` endpoint keep pointing at the integration's own row (the same
  URL, token and salt-derived secret), so those writes land where
  v0.4.9 reads; the kind check of that table is widened `NOT VALID`
  for the workflows' new endpoints.
- **Copied once, as read.** A source is marked copied and its workflow
  stored in one transaction, under a lock of its id, so the two never
  both fire. A source is marked only as the copy read it: one edited or
  deleted meanwhile is not copied, and the next round copies it as it
  is then. A paused rule is copied paused (`sourcePaused`). A copy still
  paused as the copy left it (`sourcePaused`, `ownerLost`, `review`)
  that never ran goes once its source is deleted (after a rollback), but
  a person's.
- **The source follows its copy.** One rule: the source is active while
  its copy runs as it was copied, paused while the copy is disabled,
  has a version written since or an owner who may no longer sign in
  or reach its channel (a recurring task, which has no pause, is
  deleted), and deleted once the copy is; a deleted copy keeps its id
  until then, so it never comes back. A paused command becomes its
  workflow's endpoint, which the release before ignores; a resumed one
  comes back with the visibility it was copied with, a resumed webhook
  as the person who owns the workflow, reaching internal hosts only
  while the workflow may. Each change of a copy applies the rule in its
  own transaction (a source that cannot be paused or deleted fails the
  change), and each round applies it to every copy and every
  copied source. A rollback through `deploy.sh` restores the backup
  taken before the upgrade (`STOP=v0.5.0`), so the copies, and all
  written since, are gone, and upgrading again copies the sources
  again; the rule matters for a release before started on the
  upgraded database without that restore.
- **The operations go** in 0.5.0, with the agents' break (ADR 0040):
  `/agent-event-rules`, the recurring tasks' and the
  integrations' webhook and command operations; `BREAKING CHANGE` names
  the workflow operation for each. Follow-ups an assistant set itself
  and connectors' long jobs stay tasks; observe mode is an agent's
  addressing, no workflow. A person's own assistant's
  `schedule_task` sets up their own workflow (`schedule` → `agent` in
  their direct conversation), only with their yes, which no trust rule
  lifts.

## Authoring

A workflow is built on a page of its own, the **workflow builder**,
never in the channel's side panel; the channel's Workflows tab, Settings
→ Workflows and the admins' overview list workflows and open it.

- **On a desktop, a graph beside the list.** The graph draws the
  trigger and the steps top to bottom, a `condition` or `parallel` as
  branches side by side that join again, with pan, zoom and fit. Steps
  come from a palette of the catalog's kinds and are dragged onto a
  drop point between steps or into a branch; a placed step is dragged
  to move it. Selecting a step opens its form in a panel beside the
  graph. The list beside it is the same definition, in reading order,
  and follows the selection.
- **On a phone, the list alone**: "When" (the trigger) and "Then" (the
  steps) as cards in one column, `condition`, `parallel` and `repeat`
  indented under a heading ("Branch 2 of 3").
- **Every drag has a way without dragging** (WCAG 2.2, 2.5.7): "Add
  step" at each drop point and "Move up", "Move down", "Move to branch"
  on each step, in the graph and the list; the graph is reached with
  the keyboard by its arrow keys, and a screen reader reads the list.
- **One form per step**, built from the catalog's schema with
  design-system fields; values of earlier steps come from a picker, and
  `validateWorkflow` marks problems on the step in the graph and on the
  field. Changes are a draft until "Save version".
- **The run view is the same graph and list** of the version the run
  runs, with each step's state, the branches it took, its waits and what
  did not run.
- **The graph is the design system's**: a flow editor built on its
  `NetworkGraph` (layout, pan and zoom, keyboard navigation), released
  there first; Aiyori adds only the catalog and the forms.

A person can also describe the workflow to an agent and review the
proposal in the builder.

## Templates and the channel document

- A template's `workflow` part is this definition with placeholders,
  created through `createWorkflow` as the applier and checked by
  `validateWorkflow`; afterwards it is an ordinary workflow ([Templates](../explanation/templates.md)).
- The channel document's upkeep is a built-in workflow (`quiet`, then
  one `agent` step of the run kind `upkeep`). A channel's owners
  switch it on in the channel's list of workflows by choosing its
  assistant, set the trigger's three values there (`setChannelUpkeep`),
  and see the same run history and cost as for their own workflows;
  `updateWorkflow` switches it off and on and refuses its name, steps
  and autonomy, which is the channel's (`Workflow.builtIn`;
  [Record, documents and polls](../explanation/documents-and-polls.md)). A
  built-in definition ships in the binary and does not count toward the
  workflows per channel. Its runs count toward the runs per hour, and
  its `agent` steps toward the channel's shared hourly cap and the
  channel side's billing, as any workflow's do.
  Its step waits for the assistant's run, which posts no answer, and
  looks again each minute; canceling the workflow run ends it.
- A vote is a `poll` step, a named person's yes an `ask` step. Both are
  chat's interactions; the engine counts nothing itself.

## Consequences

- Chat gets the asking kind `workflow`, an access for a workflow's
  account acting within its owner's rights, a mark on messages posted
  for a person, and the conversation's autonomy setting and labels. `memory`,
  `documents` and `integrations` emit events modules can hear; `integrations` gets a webhook kind and an endpoint kind for
  workflows.
- Entries and document changes a workflow writes count at once unless
  the channel or the workflow says `propose`. A wrong one is undone by
  a person, after the fact.
- A workflow outlives the key that enabled it. Revoking a key no
  longer stops what it set up; pausing or deleting the workflow does,
  and the audit names the key that enabled each version.
- A person's workflow posts in their name wherever they may post. The
  mark tells readers it was automation; the limits on runs are what
  keeps it from flooding a channel.
- There is no loop over a list: "for each open action item" is a
  `recordChanged` trigger per item or an outside system.
- Answers to a workflow's form are read by its managers; the form says
  so under its text, in the language of whom the workflow acts for.

## Alternatives weighed

- **The list alone, in the channel's side panel**: fits a phone, but on
  a desktop branches and joins are hard to follow and every move is a
  click. The list stays for phones and as the graph's accessible twin.
- **A free canvas** (nodes placed by hand): positions to store and keep
  in order, and no reading order; the graph lays itself out from the
  definition.
- **An outside engine (Temporal, n8n) or a second queue**: one more
  service with its own permissions, audit and backups. River and rows
  claimed with `SKIP LOCKED` already carry tasks, reminders and
  deliveries.
- **Workflows act as their creator**: messages would read as typed by a
  colleague, and every workflow would end with a person's account.
- **Its own account alone, without the owner's ceiling**: a workflow
  would keep reading a channel its creator was removed from.
- **A workflow bound to the API key that enabled it** (ADR 0009's rule
  for later work): every key expires, so every workflow an agent set up
  would stop on a date nobody chose.
- **Admission per channel, or step kinds for admins only**: a second
  permission model beside the owner's rights, which already decide.
- **Automation only proposes**: every entry waits for a click, and
  people stop reading proposals. Marked, notified and undoable is the
  safeguard; `propose` is there for the channels that want the click.
- **Steps strictly in order**: "ask legal and finance, go on when both
  said yes" would take two workflows and a third to join them.
- **Let the assistant do the writing with its tools**: a model chooses
  the target; [Trust rules](../explanation/trust-rules.md) refuses that where nobody waits.
- **An expression language (CEL) or scripts in steps**: no form can
  edit them, and data could become a target.
- **Cron strings**: no time zone, and no form on a phone.
- **Copying the trigger's text into the run**: a second copy beside
  retention, erasure and holds.
- **A slot through which every module adds kinds**: only six modules
  have steps; imports in one direction are checked by the module graph.
- **Tables or lists for business data**: a system of record by another
  name.
- **Keep event rules and integrations beside workflows**: two limits,
  two logs and two places owners look for what runs on its own and what
  costs them.
- **Integrations as agents** (ADR 0040, Alternatives): an outside
  system's own JSON needs steps to become a message.
- **Workflows in encrypted channels run by a member's browser**: runs
  only while that browser is open, and with that person's keys.
