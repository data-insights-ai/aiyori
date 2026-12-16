---
id: AGT-1
title: Invocations, context grants and mention without membership
status: open
depends: []
---

Step 1 of ADR 0040. The `agents` module gets its schema: invocations,
read handles, conversation policies and yeses, switches, notices and the
envelope opt-in, each part in its own package under `agents/internal/`,
and `internal/modules/agents/README.md` is rewritten for them. Chat
calls `chat.Invocations` in the message's transaction, and `chat.Access`
carries the invocation's grant instead of `AnswersIn`. Hosted runs and
account webhook deliveries are written as invocations too; `runtime` is
derived and added to `User` with its rule.

Done when:

- An external agent (webhook and the owner's opt-in), mentioned where it
  is no member and the workspace switch is on, gets the
  `accountInvoked` webhook with its own `InvocationEnvelope` schema in
  `api/modules/integrations.yaml`, reads only its grant with the read
  handle and its own key or OAuth grant, and answers into the reply.
- A person's external agent is invocable only where its owner is a
  member; its grant is capped by what asker and owner read.
- A hosted assistant, the organization's or a person's, answers a
  mention in a direct conversation of people exactly as today, whether
  or not its owner is in it.
- A hosted assistant that is no member of a channel answers there only
  behind the workspace switch and the conversation's policy, with the
  thread as default grant, paid by the channel side, and with only the
  connectors ADR 0010 allows that channel.
- A guest cannot mention an agent that is no member (picker and check);
  an encrypted conversation refuses every runtime.
- Integration and workflow accounts are `none` whatever keys they hold;
  removing the webhook or the opt-out turns an agent `none` and closes
  its open invocations as `agentUnreachable`, with their handles.
- An external invocation writes no row that `AnswersIn` reads as an
  open answer.
- A member service account gets `accountReached` as today, logged with
  trigger `membership` and not capped; an `external` agent gets
  `accountInvoked` only where it is no member.
- Without the agents module, `chat.Invocations` refuses every mention
  without membership; `assistant` and `integrations` list `agents` in
  `Needs`.
- `agents` is `AlwaysOn: true`; the A2A and AG-UI endpoints are switched
  off by the part `agents.endpoints`.
- `deploy/OPERATIONS.md`, Kill switches: `agents` leaves the list of
  module switches and joins `holds` and `encryption` as having none;
  `agents.endpoints` joins the parts; an upgrade note says to take
  `SWITCHED_OFF=agents` out of the environment (or replace it with
  `agents.endpoints`) before the upgrade. `docs/reference/configuration.md`
  (`SWITCHED_OFF`) matches.
- The handle ends after 15 minutes and on every event ADR 0040 lists,
  each with a unit test.
- Message depth follows ADR 0040; past `chat.MaxAgentDepth` an
  invocation is refused for every runtime.
- `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`,
  `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` and
  `AGENT_INVOCATION_RETENTION` (defaulting to the configured
  `ASSISTANT_RUN_RETENTION`) are in `docs/reference/configuration.md`.
- Erasing an asker, and the retention sweep, set `asker_id` to the nil
  id as runs' `requested_by` is today; the sweep keeps held rows.
- The export and erasure of every person column follow ADR 0040's
  table: `invocations.asker_id`, the owner through the agent,
  `consents.member_id`, `notices.person_id`, `policies.set_by`,
  `envelopes.opted_in_by` and `switches.off_by`, each with a test.
- An erased member's yes no longer counts: the grant drops back to the
  asker's message until the remaining members agree.
- Erasure takes the advisory lock `chat.holds` shared, asks
  `chat.Holds` in its transaction and keeps what ADR 0040 names for a
  held conversation.
- Channel policy changes post a system message and show the banner;
  direct and group yeses, later members and withdrawal work as ADR 0040
  says; the notice shows on first use and on a new host; the badge
  names the runtime and the log.
- The log is visible as ADR 0040 says and in both people's exports.
- The migrations are expand-only, `make api-breaking` passes, and
  `docs/explanation/security.md` and `assistants.md` describe the new
  state.
