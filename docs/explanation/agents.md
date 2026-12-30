# Agents

The decision is [ADR 0040](../adr/0040-agents.md); this page holds how it works and why.

Before 0.5.0, Aiyori had four kinds of non-human account, each with its
own rules for being asked, reading and paying:

- an **assistant** ([How assistants are built](../explanation/assistants.md#who-pays), kind `assistant`) ran in Aiyori. In a
  channel only a member answered a mention, and read the thread or the
  channel. In a direct conversation of people it was no member and read
  the whole conversation up to the message while its answer was open
  (`chat.Access.Answering`, found through `AnswersIn`);
- a **person's service account** (kind `service`) for an outside tool
  got ids, and text while its key read the conversation, through its
  webhook, only where it was a member, and was in no channel its owner
  was not (security.md);
- an **integration** (incoming and outgoing webhooks, slash commands)
  posted as a service account of the workspace;
- a **workflow's account** (ADR 0037) posted without a key.

So an outside agent had to join a channel to be asked, and then read
everything posted there. A run was recorded in `assistant.runs`, a
webhook delivery in `integrations`, and their limits, consent and log
differed. Each new kind of agent would have added a fifth set, and people met
three names (assistant, service account, integration) for what is
either someone they ask or something that happens on its own.

## Two things act without being a person

- an **agent** is someone people ask: it answers and acts, in Aiyori
  or outside (this page);
- a **workflow** is something that happens on its own: when a trigger
  fires, it runs its steps (ADR 0037). Incoming and outgoing webhooks,
  slash commands, event rules and recurring tasks are workflows; a
  workflow's account is part of it and no agent.

The accounts Aiyori runs for a connection of the workspace (a
provisioning connection's, a meeting feed's) are neither: kind `system`,
never asked, never listed among agents, shown with the connection's
name.

## Words

| Word | Means |
|---|---|
| agent | an account someone made to be asked: an owner (the organization or a person), a badge, addressing, a context grant and a runtime |
| runtime | where the agent's work runs, chosen when it is made: `hosted` (in Aiyori) or `external` (outside) |
| invocation | one call of an agent: agent, asker, conversation, trigger, hops |
| context grant | what one invocation may read |
| read handle | the credential an external agent adds to its own to read within one invocation's grant |
| asker | the person whose message started the invocation, or the owner of the workflow whose step did |

## One thing: the agent

An agent is one thing in the web app and the API. "Assistant" and
"service account" leave both; how an agent runs is a property of it, not
a kind of its own.

- **The web app** says "agent" everywhere: one list, one **New agent**
  whose form first asks where it runs (**in Aiyori**: provider, model,
  instructions, tools; **outside**: keys and a webhook), one dialog
  whose sections follow the runtime. Templates, the workflow step that
  asks one, badges, the mention picker and the handbook say "agent".
- **The API** has one collection, `/agents`. `createAgent` takes the
  owner and its `runtime` (`hosted` or `external`), the same field every read returns; a hosted agent's
  settings come with it. What only one runtime has lives under the
  agent and answers `409 wrongRuntime` for the other:

  | Under `/agents/{agentId}` | For |
  |---|---|
  | the agent itself, `disable`, `enable`, `capabilities` | every agent; `capabilities` says what it may do when asked: a hosted one its instructions, skills and connectors, one outside its grant and what it may post |
  | `versions`, `evaluation-sets`, `evaluations`, `notes` | hosted: they version, test and remember what Aiyori runs |
  | `api-keys` (with `owner-access`), `webhook` (with `secret`, `deliveries`), `envelope` | outside: a hosted agent acts through its runs, never with a key of its own |

  The workflow step `agent` (ADR 0037) asks either
  ([A workflow's step](#a-workflow-s-step)).

  `/assistants`, `/service-accounts` and `/me/service-accounts` go; the
  operations take the agent's name (`createAgentApiKey`,
  `listAgentVersions`, …) and so do their MCP tools.
- **A user's `kind`** is `person`, `agent`, `workflow` (the account a
  workflow posts as, shown with the workflow's name) or `system` (a
  connection's, above); an agent's
  `runtime` says how it runs, in the API, the webhook payloads and the
  A2A card alike.
- **The badge names the exception.** A hosted agent's badge says
  "Agent"; an external one's says "Agent · outside" and the host its
  webhook sends to, so a reader sees on the message that what it read
  left Aiyori. The badge opens what that means.
- **`invocations` owns `/agents`** and creates an agent through two ports
  defined there: identity's account for one that runs outside,
  assistant's for a hosted one, refused with `agentUnreachable` while
  `assistant` is switched off. The fragments of `assistant`, `memory`,
  `identity` and `integrations` keep the paths of their parts under
  `/agents/{agentId}`. An existing integration's account becomes its
  workflow's (ADR 0037), and is no agent.
- **Inside, the names stay in 0.5.0.** v0.4.9 must run on 0.5.0's schema
  for a rollback, so the database keeps `kind` `assistant` and `service`
  and the API maps them. A later release may rename them with a
  `-- contract:` migration once no release it rolls back to reads them;
  the module `assistant` and its schema keep their names. In older ADRs
  "assistant" means a hosted agent and "service account" one that runs
  outside.

## Addressing is the same for every agent

- An agent is reached by **mention, direct conversation and
  membership**, by **observe mode** where the operator allows it, and
  by a workflow's `agent` step. What happens on its own (a schedule, a
  command, a call from outside) is a workflow's trigger, never an
  agent's.
- Each call is an **invocation** (agent, asker, conversation, trigger,
  hops). It is the one record of a call, for hosted and external agents
  alike, is written in the transaction that stores the message, and is
  the audit row. A workflow's step that asks
  an agent is an invocation with the workflow's owner as asker; the
  workflow's other steps are in its run history (ADR 0037).
- **Mention without membership** lets an invocable agent answer where it
  is no member, for the asker who is one, while the invocation's reply
  is open. It reads within its grant, writes only that reply, and never
  joins. Where it applies:
  - **a person's external agent** only where its owner is a member too,
    with a grant capped at what both the asker and the owner read. This
    keeps today's boundary that a person's service account is in no
    channel its owner is not: the owner's outside tool never reads a
    conversation the owner cannot. Who may ask it there is its owner's
    choice, made with the opt-in: **only the owner** (`owner`, the
    first offered) or **any member** of such a conversation
    (`members`); **nobody** is no opt-in. The choice exists because the
    agent acts with its owner's tool and, often, the owner's own model
    account: a member who may ask it spends what the owner pays for.
    `Admit` refuses any other asker as `askerNotOwner`; the grant's
    limits stay as they are. An opt-in from before the choice keeps
    `members`, which is what it allowed.
  - **an organization's external agent** where the conversation's policy
    admits it (Consent, below).
  - **hosted agents**, the organization's and a person's, keep today's
    behaviour: a member answers as today, and a mention in a direct
    conversation of people reads that conversation, now as a grant,
    whether or not the assistant's owner is in it (its run uses the
    asker's connections, [Agent tools and sandbox](../explanation/agent-tools.md)). In a channel, a hosted agent that is
    no member answers only behind the same workspace switch and
    conversation policy as an external one, with the thread as its
    default grant; the channel side pays ([How assistants are built](../explanation/assistants.md#who-pays)), and its tools in
    that channel are only those [Agent tools and sandbox](../explanation/agent-tools.md) allows the channel (the asker's
    connections, the channel's shared ones, organization connections an
    admin allowed for it). A channel with assistants off admits none.
  - never for a **guest** asker: the mention picker offers a guest no
    agent that is no member, and the check refuses it ([Guests](../explanation/guests.md)).
- **Hops and loops.** Every message an agent account posts has a depth:
  the highest hops of its open invocations in that conversation, and at
  least 1 when it has none. An invocation started by a message counts
  that message's depth plus one; past `chat.MaxAgentDepth` (3, [Agent tools and sandbox](../explanation/agent-tools.md))
  it is refused, for every runtime. A person's message has depth 0.

## The context grant

Per invocation, one of: **ids only**, **the message**, **the thread**,
**the conversation**, or one of these **plus documents** ([Record, documents and polls](../explanation/documents-and-polls.md)). The
default is the thread for a hosted agent and the message for an
external one. A grant never reaches beyond what the asker reads, for a
person's external agent beyond what its owner reads, and in a
conversation with a guest beyond what the guest reads ([Guests](../explanation/guests.md)). An
end-to-end encrypted conversation (ADR 0006) is refused for every
runtime, at every grant.

Chat checks the grant of this one invocation: `chat.Access` gains the
invocation and its grant, which `Access.CanRead` and the writes consult,
and it does not reuse `AnswersIn` or an open answer as proof. A member's
access stays as it is.

## The runtime

| Runtime | When | Answers |
|---|---|---|
| `hosted` | kind `assistant`: provider, model, instructions, tools, trust rules ([How assistants are built](../explanation/assistants.md#who-pays), [Agent tools and sandbox](../explanation/agent-tools.md), [Trust rules](../explanation/trust-rules.md)) | the run streams into the invocation's reply, as today |
| `external` | an agent made to run outside: keys or OAuth grants, and a webhook if it wants to be told | as a member, today's `accountReached` payloads at its webhook; where it is no member, once its owner opted in to the envelope, Aiyori sends an invocation envelope; the agent reads within the grant with the read handle and answers into the invocation's reply |

- **The runtime is chosen when the agent is made and never changes.**
  Whether an external agent can be asked where it is no member is
  derived, `askable` in the contract: it has a webhook and its owner's
  envelope opt-in; `askers` beside it says who may ask it (`owner`,
  `members`, or `everyone` for the organization's), so the mention
  picker offers it only to them. Keys and grants never change it. An MCP-only client
  (a key or OAuth grant, no webhook) cannot be told of an invocation,
  so it is not askable and is reached as a member, as today.
- **What a member receives does not change.** An external agent where it
  is a member gets today's `accountReached` payloads at its webhook, if
  it has one. Each such delivery is logged as an invocation with trigger
  `membership` and is not capped, so existing bots behave as before. It
  gets `accountInvoked` only where it is no member. One that is not
  askable is never invoked without membership and never offered for it
  in the mention picker.
- **Losing `askable` closes open invocations.** The integrations module
  emits `account_webhook.changed` in the transaction that removes the
  webhook; the opt-out is the invocations module's own write. Either way
  the invocations module closes that agent's open invocations as
  `agentUnreachable` and ends their handles, in the opt-out's
  transaction or in the job that hears the event. A key or grant that
  expires changes no runtime: the handle stops working at once because
  each call needs a live credential, and the reply fails as `timedOut`
  at the handle's end.
- **The read handle** is a token bound to one invocation: its agent,
  conversation, grant and open reply. It is modelled on
  `Aiyori-Owner-Access` ([OAuth for MCP clients](../explanation/mcp-oauth.md)) and the skill run key ([Agent tools and sandbox](../explanation/agent-tools.md)).
  - It is valid only together with a live credential of the same agent
    account: an API key or an OAuth grant, both. It is never combined
    with `Aiyori-Owner-Access` or with a key's channel limit into a
    union: a call carries the handle or the owner's handle, not both,
    and a handle reads only its grant, whatever the key may read.
    It comes in the header `Aiyori-Invocation` or as an argument of the
    MCP tools `read_question` and `answer_question`, for a client whose
    headers are fixed; both are checked alike. As an argument the agent's
    model sees it, which is why it opens nothing without the credential.
  - It reads nothing outside the grant and writes nothing but the reply,
    in a public channel too: a call that carries the handle reads only
    the grant there, so what the handle promises holds everywhere. The
    agent's own key without the handle keeps reading public channels as
    every account but a guest does; the grant limits what the invocation
    reads, not what the agent may read anyway.
  - It lives 15 minutes from the envelope, or as long as a workflow's step
    waits (7 days at most), and never past the reply's close; an external reply still open then fails as `timedOut`.
  - It ends at once when: the reply closes or is stopped; the asker is
    disabled, erased or loses the conversation; the mention is deleted
    or edited; the conversation's policy or the workspace's or
    conversation's switch turns off; the agent is disabled or one of its
    keys or grants is revoked; the agent's owner changes, or, for a
    person's external agent, the owner loses the conversation or narrows
    who may ask it from members to the owner alone; the module
    `integrations` is switched off.
- **The envelope** has a schema of its own, `InvocationEnvelope`, sent as
  a new webhook `accountInvoked` of the contract beside
  `accountReached`, with `type: invocation` and a `version`. It carries
  ids, the grant and the handle, never text. Adding it is no break for
  `make api-breaking` (a new webhook, and an added enum value is only a
  warning); what protects receivers that do not know it is the opt-in:
  it is sent only to an agent whose owner opted in per agent, and
  without that the webhook gets only today's payloads. Once released,
  its own changes are checked like every payload (ADR 0033).
- **A workflow's account** (keyless, ADR 0037) is no agent: it is never
  invoked, never in the agents list or the mention picker, and keeps
  every rule of ADR 0037.

### A workflow's step

A workflow's `agent` step ([Workflows](../explanation/workflows.md#an-agent-that-runs-outside)) asks an
external agent with a message that mentions it. The call is an invocation
of trigger `workflow`, opened in the transaction that stores the message,
with the workflow's owner as asker, and stays open exactly while the step
waits:

- **A member** gets today's `accountReached` payload, though the message is
  a workflow account's, which otherwise reaches no tool: the call was
  admitted at its depth and ends with the step, so two agents cannot answer
  each other forever. Its delivery logs no second invocation. Its next
  message in the question's thread, or at the top of a direct
  conversation, is the answer; it needs no webhook to answer. A message
  posted with the payload's `replyId` as its id is the answer wherever it
  stands; sent again, it gets the message that answered.
- **One that is no member** gets its envelope and answers under the
  `replyId`, as for any mention, also once it became a member. Its read handle lives until the step's
  deadline, 7 days at most, and ends early by every event above.
- **When the wait ends** without an answer the call closes as `timedOut`
  or `stopped`, and the handle with it.

## Inside and outside differ, and Aiyori says so

- **Custody.** What an external agent received is beyond Aiyori's
  retention, erasure and legal hold (ADR 0016, [Legal holds and eDiscovery](../explanation/legal-holds.md)). They cover only
  what was sent (recorded by id, never text) and the answer.
- **Enforcement.** Taint, confirmations and held answers ([Trust rules](../explanation/trust-rules.md))
  exist only for hosted agents. For an external one the levers are the
  context grant, what it may post (reply, react, propose), and
  proposals (security.md) where its owner wants to read first.
- **Trust in the answer.** An external answer is opaque material, as a
  tool result is: a hosted agent that reads it is tainted.
- **Cost.** Aiyori does not see what an external agent spends, so it
  caps invocations for every runtime:
  `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` (default `30`) and
  `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` (default `60`). Deliveries to
  a member (trigger `membership`) are not capped, so existing bots do
  not change. A hosted run
  also keeps its own limits (`AI_RUNS_PER_PERSON_PER_HOUR`, the keys'
  budgets).

The web app never shows a hosted-only control for an external agent.

## Consent

| Who | Decides |
|---|---|
| the operator or an admin | which runtimes exist, observe mode, the internal hosts a webhook may reach, the workspace switch for mention without membership |
| the agent's owner | creates the agent, its keys, its webhook and the envelope opt-in with who may ask it where it is no member, from a browser session (ADR 0009) |
| the asker | the mention is the asker's consent to that invocation |
| the conversation's policy | for an external agent, any grant beyond the asker's own message |

- **Mention without membership** of external agents, and of hosted
  agents in channels, is off by default per workspace. Where an admin
  turns it on, each conversation has a switch that can only turn it off
  there.
- **In a channel** its owners set the grant per agent. The change posts a
  system message ([System messages](../explanation/system-messages.md)) naming the agent and the grant, and a banner
  above the messages says which outside agents read more than the
  asker's message.
- **In a direct or group conversation** every member says yes once per
  agent. A member who joins later has not said yes, so the grant falls
  back to the asker's message until they do. Any member withdraws their
  yes at any time, which ends open handles of that agent there. The
  conversation's details list each agent with who said yes and who has
  not.
- **Everywhere else**, and until a yes stands, the grant stays at the
  asker's message.
- Guests' conversations get no more than what the guest reads;
  encrypted conversations nothing.

## The invocation log

One log for every runtime: asker, agent, conversation, trigger, time,
hops, outcome and cost where known, never text.

- **Who sees it.** Admins see every invocation, by ids. A person who owns
  an agent sees its invocations only in conversations they read. For a
  person's external agent that is every invocation without membership,
  since its owner must be a member; a person's hosted assistant asked in
  a direct conversation of people its owner is not in shows its owner
  nothing of it.
- **Askers are told.** The badge names the runtime and says that a log
  exists. The first use of an external agent shows a notice naming the
  host its webhook sends to, and again when that host changes.
- **Retention and erasure, as runs today.** The asker is kept for
  `AGENT_INVOCATION_RETENTION`, which defaults to the configured
  `ASSISTANT_RUN_RETENTION`. Past it, and when the asker's account is
  erased, the invocation's `asker_id` becomes the nil id, as
  `ForgetRequestersBefore` and `ForgetRequester` do to
  `assistant.runs.requested_by`: the row keeps agent, conversation,
  trigger, outcome and cost and names nobody. Legal holds cover the
  retention sweep: it asks `chat.Holds` (`module.Core.Holds`) in its
  transaction, so an invocation in a held conversation keeps its asker
  for the hold.
- **Export and erasure of every person column.**

  | Column | Export | Erasure |
  |---|---|---|
  | `invocations.asker_id` | the asker's own invocations | the nil id, as above |
  | the agent's owner (through the agent) | their agent's invocations, without other askers' ids | follows the agent, as identity erases the account today |
  | `consents.member_id` | the person's yeses | deleted; the grant drops back to the asker's message until the remaining members agree |
  | `notices.person_id` | the notices shown to them | deleted, so the notice shows again |
  | `policies.set_by` | the policies they set | the nil id; the policy stays the channel's |
  | `envelopes.opted_in_by` | the opt-ins they gave | the nil id; the opt-in stays the agent's |
  | `switches.off_by` | the switches they turned off | the nil id; the switch stays off |

  Erasure takes the advisory lock `chat.holds` shared and asks
  `chat.Holds` in its transaction ([Legal holds and eDiscovery](../explanation/legal-holds.md)). In a held conversation it
  keeps the invocations and the consents, policies and switches as they
  were, for the hold; it deletes notices and nils the other columns only
  outside held conversations. A consent kept for a hold is marked erased
  (`erased_at`): it counts for the hold only, never as a yes, so the
  grant drops back as if it were deleted. Once the hold is released, the
  first retention sweep finishes the erasure as runs and memory do
  (`identity.ErasedSweep` over identity's erased accounts): the kept
  askers, setters and switchers become the nil id and the kept consents
  are deleted.

## Ownership

A new feature module `invocations` (ADR 0018) owns the invocation
table, grants and handles, the conversation policies and yeses, the
switches, the notices, the envelope opt-in and the log, and their part
of a person's export and erasure. Chat core gets one port,
`chat.Invocations`, that it calls with the transaction that stores the
message, as it opens an answer today; the module implements it. Its
parts each get their own package under `invocations/internal/`
(invocations, grants and handles, consent, notices, envelopes, personal
data), and its README names them.

**`invocations` cannot be switched off.** The module is
`AlwaysOn: true`, like `holds` and `encryption`, and `assistant` and
`integrations` list it in `Needs`, so `module.BuildAll` refuses a build
that keeps them without it. This is simpler than a switch: one switch
would have to decide for three modules what a hosted run, a webhook
delivery and a mention mean without a log, a grant or a cap. To stop
agents, an admin uses the switches there are:

- **The workspace switch for mention without membership** stops every
  external agent at once: it ends every open handle, and no new
  invocation without membership starts.
- **`integrations` switched off** ends every external agent's open
  handles, and while it is off `chat.Invocations` refuses new external
  invocations without membership.
- **`assistant` switched off** stops hosted runs as today, and while it
  is off `chat.Invocations` refuses new hosted invocations in channels
  the assistant is not in.

Only invocations without membership that ADR 0040 adds are refused:
an external agent's (grant and handle) and a hosted agent's in a channel
it is not in (grant). Deliveries to a member (`accountReached`),
mentions of a hosted assistant that is a member, and a hosted
assistant's answer in a direct conversation of people keep today's
behaviour of a switched-off module (deploy/OPERATIONS.md, Kill switches): they
wait in its paused queue and run once it is on. A refused invocation
never refuses the message: the message posts, and the invocation's
reply closes at once with the problem `agentUnreachable`, which the
asker sees, for an external and a hosted agent alike. `agentUnreachable`
covers both a switched-off module and an unreachable external agent;
`disabled` keeps its public meaning, that the assistant is disabled.
Adding `agentUnreachable` to `AnswerProblem` is additive under ADR 0033.

A build that leaves all three modules out still fails closed: chat's
default `chat.Invocations` refuses every mention without membership, so
no agent reads a conversation it is not in.

The module `agents` stays as it is: switchable, owning the A2A and AG-UI
endpoints, without data. `SWITCHED_OFF` and the kill switches do not
change.

```
invocations.invocations  id, agent_id, asker_id, channel_id, message_id,
                         reply_id, trigger, hops, grant, runtime, host,
                         outcome, cost, created_at, closed_at
invocations.handles      invocation_id, token_hash, expires_at, ended_at,
                         end_reason
invocations.policies     channel_id, agent_id, grant, set_by, set_at
invocations.consents     channel_id, agent_id, member_id, said_at,
                         erased_at
invocations.switches     channel_id, off_by, off_at
invocations.settings     the workspace switch
invocations.notices      person_id, agent_id, host, shown_at
invocations.envelopes    agent_id, version, askers, opted_in_by,
                         opted_in_at
```

## Compatibility and the path

- **The breaks of 0.5.0** (ADR 0033, a new minor), each marked `BREAKING
  CHANGE` with what a client calls instead: a user's `kind`;
  `/assistants` and `/service-accounts` moved to `/agents` with their
  operations and MCP tools renamed; integrations, event rules and
  recurring tasks as workflows (ADR 0037); one `/proposals` for what
  waits for a person; `/ai-keys` as `/ai-providers`; one scope schema
  for rules, skills and connectors. Everything else only adds:
  `runtime`, `askable`, the opt-in webhook `accountInvoked`. The schema is expand-only: invocations are new
  tables, and runs and deliveries are written there too until no
  release reads them alone.
- **Rollback.** An external invocation opens no row the previous
  release reads as an open answer (`AnswersIn`), and the previous
  release knows no read handle. So a rollback widens no access: it ends
  every mention without membership of an external agent.
- **Built in steps.** The invocation table, the context grant, the read
  handle, the envelope and mention without membership came first, then
  one settings page and one set of operations for every agent, then the
  agent as one thing, integrations as workflows and the other breaks of
  0.5.0.

## Where it shows

- **Settings → Agents** replaces Settings → AI → Assistants
  (`settings/ai/assistants`) and Settings → Security → Service
  accounts; **Admin → Agents** replaces Admin → AI → Assistants and
  Admin → Organization → Service accounts, with the workspace switch,
  the caps and the invocation log.
- The channel details' **AI** tab becomes **Agents**: members, the
  conversation's policy and who said yes. Unlike the AI tab, which hides
  where a conversation is not integrable, it shows in direct and group
  conversations that are not encrypted too, by a `shown` rule of its
  own, since that is where consent is given, seen and withdrawn.
- Skills, skill proposals, rules, AI keys, connectors (personal and
  catalog) and instructions stay where they are, linked from an agent's
  hosted section. API keys stay personal.
- `/connect` shows the agent with its runtime and the opt-in.
- Admin → Commands and the channel's **Integrations** tab go: webhooks
  and commands are workflows, in the channel's and the admins' lists of
  workflows; meeting feeds stay.
- In chat: the mention picker, badges, notices, the banner, the
  "read: …" line naming an answer's grant, and proposal cards.

## Consequences

- An outside agent is asked by mention like an assistant and sees only
  what its grant allows, not the whole channel it would otherwise join.
- Every runtime is limited, logged and exported in one place; a new
  kind of agent adds a runtime, not a new set of rules.
- People meet two things, agents and workflows; every other account that
  is no person is a connection's (`system`) and acts for no one.
- An admin who turns on mention without membership lets members send
  what they read to hosts that agents' owners chose; the notice and the
  log make that visible, not reversible.
- Hosted-only safeguards stay hosted-only; the documentation and the web
  app say which apply to which agent.

## Alternatives weighed

- **Two words for the two runtimes** ("assistant", "service account"):
  people see two things where there is one, choose between two "New"
  buttons and two dialogs, and an API client learns two collections
  for the same account.
- **"Assistant" and "app" as two words in one list**: the words leave
  the difference that matters for trust (does what it reads leave
  Aiyori) to a convention people must learn, the web app and the API
  differ, and a third runtime needs a third word. The badge states it
  instead.
- **Integrations as agents** (an incoming webhook as a posting key of an
  outside agent, an outgoing webhook as one that listens): what an
  outside system sends is its own JSON, which a workflow's steps turn
  into a message; as a key it would be a second way in beside the
  workflow's `webhook` trigger.
- **Every non-human account an agent, a workflow's and an
  integration's too** (runtime `none`): they appear where people ask
  agents but cannot be asked, and need rules of their own to keep them
  from being edited there.
- **Separate concepts with a "mentions only" filter on the webhook**:
  the outside agent stays a member that could read the whole
  conversation, and the run log, limits and consent stay apart.
- **Outside agents only as A2A connectors behind an internal
  assistant** ([Agent tools and sandbox](../explanation/agent-tools.md)): every call costs a hosted model run and a
  provider key, the outside agent cannot be mentioned or answer under
  its own name, and its owner cannot see its invocations.
- **One runtime for all, with hosted controls on external agents**:
  Aiyori cannot enforce taint or confirmations in code it does not run;
  showing them would promise what it does not do.
- **The full conversation by default for external agents**: a mention
  by one member would send what the others wrote to a host they never
  chose.
- **A person's external agent wherever the asker is**: the owner's
  outside tool would read conversations the owner cannot. A person's
  hosted assistant runs in Aiyori with the asker's connections, so it
  keeps today's reach in direct conversations.
- **Reusing `AnswersIn` for external agents**: an open answer would be
  proof enough to read the whole conversation, and a rollback would
  keep that.
