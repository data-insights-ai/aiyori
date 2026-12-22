# 0040 Agents

## Context

Aiyori had four kinds of non-human account (assistants, people's
service accounts, integrations, workflows' accounts), each with its own
rules for being asked, reading and paying. An outside agent had to join
a channel to be asked and then read everything there, and people met
three names for what is either someone they ask or something that
happens on its own. AI models cost money per call, and what an agent
reads may carry instructions it must not follow.

## Decision

- **Two things act without being a person**: an **agent** is someone
  people ask; a **workflow** runs on its own when its trigger fires
  (ADR 0037). Incoming and outgoing webhooks, slash commands, event
  rules and recurring tasks are workflows. The accounts Aiyori runs for
  a connection of the workspace (provisioning, a meeting feed) are
  neither: kind `system`, never asked.
- **An agent is one thing** in the web app and the API: one collection
  `/agents`, a user's `kind` `person`, `agent`, `workflow` or `system`,
  and a `runtime`, `hosted` (in Aiyori) or `external` (outside), chosen
  when it is made and never changed. What only one runtime has answers
  `409 wrongRuntime` for the other. The badge names the exception: an
  external agent's names the host its webhook sends to.
- **One addressing for every runtime**: mention, direct conversation,
  membership, observe mode where the operator allows it, and a
  workflow's `agent` step. Each call is an **invocation** (agent, asker,
  conversation, trigger, hops), written with the message and kept as
  the one log, capped per asker and channel, at most 3 hops deep.
- **Mention without membership** reads only the invocation's **context
  grant** (ids, the message, the thread, the conversation, optionally
  with documents), never beyond what the asker reads, for a person's
  external agent beyond what its owner reads, or with a guest beyond
  what the guest reads; never in an end-to-end encrypted conversation.
  It is off per workspace by default; a channel's owners or every
  member of a direct conversation widen the grant past the message. An
  external agent reads its grant with a **read handle** bound to that
  invocation, after its owner opted in to the envelope; for a person's
  agent its owner chooses whether only they or any member there may ask
  it.
- **A hosted agent** runs with the asker's connections (people connect
  their own accounts; no domain-wide delegation), MCP connectors, Agent
  Skills and A2A, and runs code only in an OpenSandbox sandbox. **The
  trigger decides** who sees the result and which side pays (channel or
  personal, by the billing policy); provider keys and connector tokens
  are sealed to the work role. What it reads is material, never
  instructions: a writing or tainted call asks the person, who may lift
  that with **trust rules** that only a browser session creates, under
  the organization's caps and a judge.
- **An MCP client** connects with OAuth 2.1 as an external agent of the
  person's own, with consent per scope; Aiyori is its own authorization
  server for `/api/v1/mcp` only.
- **The module `invocations`** owns invocations, grants, handles,
  consent and the log, and cannot be switched off; without it chat
  refuses every mention without membership.
- **The breaks of 0.5.0** (ADR 0033), each marked `BREAKING CHANGE`: a
  user's `kind`; `/assistants` and `/service-accounts` as `/agents`;
  integrations, event rules and recurring tasks as workflows; one
  `/proposals`; `/ai-keys` as `/ai-providers`; one scope schema for
  rules, skills and connectors. **A rollback widens nothing**: the
  release before knows no read handle and honours every revocation.

How it works: [Agents](../explanation/agents.md),
[How assistants are built](../explanation/assistants.md),
[Agent tools and sandbox](../explanation/agent-tools.md),
[Connectors](../explanation/connectors.md),
[Trust rules](../explanation/trust-rules.md),
[OAuth for MCP clients](../explanation/mcp-oauth.md).

## Consequences

- An outside agent is asked like an assistant and sees only its grant;
  every runtime is limited, logged and exported in one place.
- Hosted-only safeguards (taint, confirmations, held answers) stay
  hosted-only; for an external agent the levers are the grant, what it
  may post and proposals, and what it received is beyond Aiyori's
  retention, erasure and holds.
- An admin who turns on mention without membership lets members send
  what they read to hosts agents' owners chose; notice and log show it.

## Alternatives

- **Two words or two lists** (assistant and service account, or "app"):
  two things where there is one, and the trust difference left to a
  convention; the badge states it.
- **Integrations as agents**, or every account an agent: an outside
  system's JSON needs steps, and agents that cannot be asked clutter
  where people ask.
- **Outside agents only behind a hosted one over A2A**: a model run per
  call, and no mention under their own name.
