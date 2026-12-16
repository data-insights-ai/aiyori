# 0040 One participant model for agents

## Context

Aiyori has four kinds of non-human account, each with its own rules for
being asked, reading and paying:

- an **assistant** (ADR 0005, kind `assistant`) runs in Aiyori. In a
  channel only a member answers a mention, and reads the thread or the
  channel. In a direct conversation of people it is no member and reads
  the whole conversation up to the message while its answer is open
  (`chat.Access.Answering`, found through `AnswersIn`);
- a **person's service account** (kind `service`) for an outside tool
  gets ids, and text while its key reads the conversation, through its
  webhook, only where it is a member, and is in no channel its owner is
  not (security.md);
- an **integration** (incoming and outgoing webhooks, slash commands)
  posts as a service account of the workspace;
- a **workflow's account** (ADR 0037) posts without a key.

So an outside agent must join a channel to be asked, and then reads
everything posted there. A run is recorded in `assistant.runs`, a
webhook delivery in `integrations`, and their limits, consent and log
differ. Each new kind of agent would add a fifth set.

## Decision

### Words

| Word | Means |
|---|---|
| agent | every non-human account: an owner (the organization or a person), a badge, addressing, a context grant and a runtime |
| runtime | where the agent's work runs: `hosted`, `external` or `none` |
| invocation | one call of an agent: agent, asker, conversation, trigger, hops |
| context grant | what one invocation may read |
| read handle | the credential an external agent adds to its own to read within one invocation's grant |
| asker | the person whose message or rule started the invocation |

"Assistant" stays the word for a hosted agent, "service account" for an
external one, in the web app and the API.

### Addressing is the same for every agent

- An agent is reached by **mention, direct conversation and
  membership**, and, where the operator allows it, by **observe mode and
  event rules**. Slash commands and outgoing webhooks become triggers
  on an agent, not participants of their own.
- Each call is an **invocation** (agent, asker, conversation, trigger,
  hops). It replaces today's assistant run and today's webhook delivery
  as the one record, is written in the transaction that stores the
  message, and is the audit row.
- **Mention without membership** lets an invocable agent answer where it
  is no member, for the asker who is one, while the invocation's reply
  is open. It reads within its grant, writes only that reply, and never
  joins. Where it applies:
  - **a person's agent** (any runtime) only where its owner is a member
    too, with a grant capped at what both the asker and the owner read.
    This keeps today's boundary that a person's service account is in no
    channel its owner is not: the owner's tool never reads a
    conversation the owner cannot.
  - **an organization's agent** where the conversation's policy admits
    it (Consent, below).
  - **hosted agents** keep today's behaviour: a member answers as
    today, and a mention in a direct conversation of people reads that
    conversation, now as a grant. In a channel, a hosted agent that is no
    member answers only behind the same workspace switch and
    conversation policy as an external one, with the thread as its
    default grant; the channel side pays (ADR 0005), and its tools in
    that channel are only those ADR 0010 allows the channel (the asker's
    connections, the channel's shared ones, organization connections an
    admin allowed for it). A channel with assistants off admits none.
  - never for a **guest** asker: the mention picker offers a guest no
    agent that is no member, and the check refuses it (ADR 0019).
- **Hops and loops.** Every message an agent account posts has a depth:
  the highest hops of its open invocations in that conversation, and at
  least 1 when it has none. An invocation started by a message counts
  that message's depth plus one; past `chat.MaxAgentDepth` (3, ADR 0010)
  it is refused, for every runtime. A person's message has depth 0.

### The context grant

Per invocation, one of: **ids only**, **the message**, **the thread**,
**the conversation**, or one of these **plus documents** (ADR 0038). The
default is the thread for a hosted agent and the message for an
external one. A grant never reaches beyond what the asker reads, for a
person's agent beyond what its owner reads, and in a conversation with a
guest beyond what the guest reads (ADR 0019). An end-to-end encrypted
conversation (ADR 0006) is refused for every runtime, at every grant.

Chat checks the grant of this one invocation: `chat.Access` gains the
invocation and its grant, which `Access.CanRead` and the writes consult,
and it does not reuse `AnswersIn` or an open answer as proof. A member's
access stays as it is.

### The runtime

| Runtime | When | Answers |
|---|---|---|
| `hosted` | kind `assistant`: provider, model, instructions, tools, trust rules (ADR 0005, 0010, 0031) | the run streams into the invocation's reply, as today |
| `external` | kind `service` with a webhook, or with a live API key or OAuth grant (ADR 0035) that reaches `/api/v1/mcp` | Aiyori sends an invocation envelope; the agent reads within the grant with the read handle and answers into the invocation's reply |
| `none` | kind `service` with neither, and every keyless account (a workflow's, ADR 0037; an incoming webhook's) | cannot be invoked; posts only |

- **The runtime is derived, never set by hand.** It changes when a
  webhook is set or removed, and when the account's first MCP-capable
  key or grant is issued or its last one is revoked or expires. A change
  to `none` closes its open invocations as `agentUnreachable`. `runtime`
  and this rule are in the contract.
- **The read handle** is a token bound to one invocation: its agent,
  conversation, grant and open reply. It is modelled on
  `Aiyori-Owner-Access` (ADR 0035) and the skill run key (ADR 0010).
  - It is valid only together with a live credential of the same agent
    account: an API key or an OAuth grant, both. It is never combined
    with `Aiyori-Owner-Access` or with a key's channel limit into a
    union: a call carries the handle or the owner's handle, not both,
    and a handle reads only its grant, whatever the key may read.
  - It reads nothing outside the grant and writes nothing but the reply.
  - It lives 15 minutes from the envelope and never past the reply's
    close; an external reply still open then fails as `timedOut`.
  - It ends at once when: the reply closes or is stopped; the asker is
    disabled, erased or loses the conversation; the mention is deleted
    or edited; the conversation's policy or the workspace's or
    conversation's switch turns off; the agent is disabled or one of its
    keys or grants is revoked; the agent's owner changes, or, for a
    person's agent, the owner loses the conversation.
- **The envelope** is a new `type` value `invocation` of the account
  webhook's payload, with a `version`, in the contract, so
  `make api-breaking` checks it (ADR 0033). It carries ids, the grant
  and the handle, never text. It is sent only to an agent whose owner
  opted in per agent; without that, the webhook keeps today's payloads.
- **Today's workflow accounts** (keyless, ADR 0037) become agents with
  runtime `none` and keep every rule of ADR 0037. An agent with runtime
  `none` is not in the mention picker.

### Inside and outside differ, and Aiyori says so

- **Custody.** What an external agent received is beyond Aiyori's
  retention, erasure and legal hold (ADR 0016, 0023). They cover only
  what was sent (recorded by id, never text) and the answer.
- **Enforcement.** Taint, confirmations and held answers (ADR 0031)
  exist only for hosted agents. For an external one the levers are the
  context grant, what it may post (reply, react, propose), and
  proposals (security.md) where its owner wants to read first.
- **Trust in the answer.** An external answer is opaque material, as a
  tool result is: a hosted agent that reads it is tainted.
- **Cost.** Aiyori does not see what an external agent spends, so it
  caps invocations for every runtime:
  `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` (default `30`) and
  `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` (default `60`). A hosted run
  also keeps its own limits (`AI_RUNS_PER_PERSON_PER_HOUR`, the keys'
  budgets).

The web app never shows a hosted-only control for an external agent.

### Consent

| Who | Decides |
|---|---|
| the operator or an admin | which runtimes exist, observe mode, the internal hosts a webhook may reach, the workspace switch for mention without membership |
| the agent's owner | creates the agent, its keys, its webhook and the envelope opt-in, from a browser session (ADR 0009) |
| the asker | the mention is the asker's consent to that invocation |
| the conversation's policy | for an external agent, any grant beyond the asker's own message |

- **Mention without membership** of external agents, and of hosted
  agents in channels, is off by default per workspace. Where an admin
  turns it on, each conversation has a switch that can only turn it off
  there.
- **In a channel** its owners set the grant per agent. The change posts a
  system message (ADR 0024) naming the agent and the grant, and a banner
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

### The invocation log

One log for every runtime: asker, agent, conversation, trigger, time,
hops, outcome and cost where known, never text.

- **Who sees it.** Admins see every invocation, by ids. A person who owns
  an agent sees its invocations only in conversations they read, which
  for mention without membership follows from the owner's membership
  above.
- **Askers are told.** The badge names the runtime and says that a log
  exists. The first use of an external agent shows a notice naming the
  host its webhook sends to, and again when that host changes.
- **Retention.** The asker is kept for `AGENT_INVOCATION_RETENTION`
  (default `87672h`, as `ASSISTANT_RUN_RETENTION`). Legal holds cover
  the log: the sweep asks `chat.Holds` (`module.Core.Holds`) in
  its transaction, so an invocation in a held conversation keeps its asker
  for the hold.
- **Export.** The asker's export holds their invocations. The owner's
  export holds their agent's invocations without other askers' ids.

### Ownership

The feature module `agents` (ADR 0018), today without data, owns the
invocation table, grants and handles, the conversation policies and
yeses, the switches, the notices and the envelope opt-in, and their part
of a person's export. Chat core gets one port, `chat.Invocations`, that
it calls with the transaction that stores the message, as it opens an
answer today; the module implements it. The `assistant` and
`integrations` modules need `agents`.

```
agents.invocations   id, agent_id, asker_id, channel_id, message_id,
                     reply_id, trigger, hops, grant, runtime, host,
                     outcome, cost, created_at, closed_at
agents.handles       invocation_id, token_hash, expires_at, ended_at, end_reason
agents.policies      channel_id, agent_id, grant, set_by, set_at
agents.consents      channel_id, agent_id, member_id, said_at
agents.switches      channel_id, off_by, off_at          (workspace switch in agents.settings)
agents.notices       person_id, agent_id, host, shown_at
agents.envelopes     agent_id, version, opted_in_by, opted_in_at
```

### Compatibility and the path

- **The public API stays compatible** (ADR 0033). A user's `kind` keeps
  `person`, `assistant` and `service`; `runtime` is a new read-only field
  beside it. Webhook payloads, slash commands, MCP tools and the A2A
  card only gain fields and the opt-in envelope type. The schema is
  expand-only: invocations are new tables, and runs and deliveries are
  written there too until no release reads them alone.
- **Rollback.** An external invocation opens no row the previous
  release reads as an open answer (`AnswersIn`), and the previous
  release knows no read handle. So a rollback widens no access: it ends
  every mention without membership of an external agent.
- **The steps**, each releasable on its own (`tasks/AGT/`):
  1. the shared invocation table, the context grant, the read handle,
     the envelope and mention without membership;
  2. one settings page and one set of operations for every agent;
  3. integrations (outgoing webhooks, slash commands) as triggers on an
     agent.

## Consequences

- An outside agent is asked by mention like an assistant and sees only
  what its grant allows, not the whole channel it would otherwise join.
- Every runtime is limited, logged and exported in one place; a new
  kind of agent adds a runtime, not a new set of rules.
- An admin who turns on mention without membership lets members send
  what they read to hosts that agents' owners chose; the notice and the
  log make that visible, not reversible.
- Hosted-only safeguards stay hosted-only; the documentation and the web
  app say which apply to which agent.

## Alternatives

- **Separate concepts with a "mentions only" filter on the webhook**:
  the outside agent stays a member that could read the whole
  conversation, and the run log, limits and consent stay apart.
- **Outside agents only as A2A connectors behind an internal
  assistant** (ADR 0010): every call costs a hosted model run and a
  provider key, the outside agent cannot be mentioned or answer under
  its own name, and its owner cannot see its invocations.
- **One runtime for all, with hosted controls on external agents**:
  Aiyori cannot enforce taint or confirmations in code it does not run;
  showing them would promise what it does not do.
- **The full conversation by default for external agents**: a mention
  by one member would send what the others wrote to a host they never
  chose.
- **A person's agent wherever the asker is**: the owner's tool would
  read conversations the owner cannot.
- **Reusing `AnswersIn` for external agents**: an open answer would be
  proof enough to read the whole conversation, and a rollback would
  keep that.
