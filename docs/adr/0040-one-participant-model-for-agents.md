# 0040 One participant model for agents

## Context

Aiyori has four kinds of non-human account, each with its own rules for
being asked, reading and paying:

- an **assistant** (ADR 0005, kind `assistant`) runs in Aiyori, is asked
  by mention, direct conversation, observe mode or an event rule, and
  may answer by mention in a conversation it is not in
  (`chat.Access.Answering`);
- a **person's service account** (kind `service`) for an outside tool
  gets ids, and text while its key reads the conversation, through its
  webhook, but only where it is a member (security.md);
- an **integration** (incoming and outgoing webhooks, slash commands)
  posts as a service account of the workspace;
- a **workflow's account** (ADR 0037) posts without a key.

So an outside agent must be added to a channel to be asked, then reads
everything posted there; an assistant asked by mention reads only the
thread. A run is audited in `assistant.runs`, a webhook delivery
elsewhere, and their limits, consent and log differ. Each new kind of
agent would add a fifth set.

## Decision

### Words

| Word | Means |
|---|---|
| agent | every non-human account: an owner (the organization or a person), a badge, addressing, a context grant and a runtime |
| runtime | where the agent's work runs: `hosted`, `external` or `none` |
| invocation | one call of an agent: agent, asker, conversation, trigger, hops |
| context grant | what an invocation may read |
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
- **Mention without membership** works for every invocable agent wherever
  the asker is a member and the conversation's policy admits it
  (below). It generalises `chat.Access.Answering`: the agent reads
  within its grant while the answer is open, writes only into that
  answer, and never joins.
- **Hops and loops.** An invocation started by an agent's message counts
  one hop more; more than three is refused (ADR 0010), for every
  runtime. An agent's message asks no agent of the same invocation
  chain again.

### The context grant

Per invocation, one of: **ids only**, **the message**, **the thread**,
**the conversation**, or one of these **plus documents** (ADR 0038). The
default is the thread for a hosted agent and the message for an
external one. A grant never reaches beyond what the asker reads, and in
a conversation with a guest beyond what the guest reads (ADR 0019). An
end-to-end encrypted conversation (ADR 0006) is refused for every
runtime, at every grant.

### The runtime

| Runtime | Has | Answers |
|---|---|---|
| `hosted` | provider, model, instructions, tools, trust rules (ADR 0005, 0010, 0031) | the run streams into the invocation's reply, as today |
| `external` | a webhook, and REST, A2A or MCP to reach Aiyori | Aiyori sends an invocation envelope with a read handle; the agent pulls context within the grant and answers into the invocation's reply |
| `none` | nothing to call | cannot be invoked; posts only (CI, an incoming webhook, a workflow) |

- **The read handle** is short-lived and bound to the invocation: its
  agent, conversation, grant and open reply. It is modelled on
  `Aiyori-Owner-Access` (ADR 0035) and the skill run key (ADR 0010): the
  agent sends it beside its own key or token, it reads nothing outside
  the grant, writes nothing but the reply, and ends when the reply
  closes, the answer times out or the asker loses the conversation.
  The envelope carries ids and the handle, never text beyond the grant.
- An agent with runtime `none` is not invocable and not in the mention
  picker. **Today's workflow accounts** (keyless, ADR 0037) become agents
  with runtime `none` and keep every rule of ADR 0037.

### Inside and outside differ, and Aiyori says so

The model is one, but a hosted and an external agent are not equal:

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
  caps invocations per asker, per channel and per hour, for every
  runtime.

The web app never shows a hosted-only control for an external agent.

### Consent

| Who | Decides |
|---|---|
| the operator or an admin | which runtimes exist, observe mode, the internal hosts a webhook may reach |
| the agent's owner | creates the agent, its keys and its webhook, from a browser session (ADR 0009) |
| the asker | the mention is the asker's consent to send that invocation |
| the conversation's policy | for an external agent, any grant beyond the asker's own message |

- **The conversation's policy** for an external agent: in a channel its
  owners decide; in a direct or group conversation every member says yes
  once per agent; until then, and everywhere else, the grant stays at
  the asker's message.
- **Mention without membership for external agents** is off by default
  per workspace; where an admin turns it on, a conversation's owners
  (every member in a direct or group conversation) may still turn it
  off.
- Guests' conversations get no more than what the guest reads;
  encrypted conversations nothing.

### The invocation log

One log for every runtime: asker, agent, conversation, trigger, time,
hops, outcome and cost where known, never text. The agent's owner and
admins see it. Askers are told that it exists: the badge names the
runtime, and the first use of an external agent shows a notice naming
the host its webhook sends to. The asker is kept for
`ASSISTANT_RUN_RETENTION`, as for runs today, and the invocation is in
the export of both the asker and the agent's owner (ADR 0016).

### Compatibility and the path

- **The public API stays compatible** (ADR 0033). A user's `kind` keeps
  `person`, `assistant` and `service`; `runtime` is a new field beside it
  (`assistant` is `hosted`, a service account `external` or `none`).
  Webhook payloads, slash commands, MCP tools and the A2A card only gain
  fields. The schema is expand-only: invocations are a new table, runs
  and deliveries are written there too until no release reads them
  alone.
- **The steps**, each releasable on its own:
  1. the shared invocation table, the context grant, the read handle
     and mention without membership for external agents;
  2. one settings page and one set of operations for every agent;
  3. integrations (outgoing webhooks, slash commands) as triggers on an
     agent.

## Consequences

- An outside agent is asked by mention like an assistant, and sees only
  what its grant allows, not the whole channel it would otherwise join.
- Every runtime is limited, logged and exported in one place; a new
  kind of agent adds a runtime, not a new set of rules.
- An admin who turns on mention without membership for external agents
  lets members send what they read to outside hosts the members choose;
  the notice and the log make that visible, not reversible.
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
