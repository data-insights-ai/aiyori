---
id: AGT-1
title: Invocations, context grants and mention without membership
status: open
depends: []
---

Step 1 of ADR 0040. A new feature module `invocations` (`AlwaysOn:
true`) gets its schema: invocations, read handles, conversation policies
and yeses, switches, notices, the envelope opt-in and the log, each part
in its own package under `invocations/internal/`, with a README
`internal/modules/invocations/README.md` that names them. The module
`agents` stays as it is. Chat calls `chat.Invocations` in the message's
transaction, and `chat.Access` carries the invocation's grant instead
of `AnswersIn`. Hosted runs and account webhook deliveries are written
as invocations too; `runtime` is derived and added to `User` with its
rule.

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
- `invocations` is `AlwaysOn: true`; `assistant` and `integrations` list
  it in `Needs`; without it, chat's default `chat.Invocations` refuses
  every mention without membership.
- `agents` keeps its kill switch and its A2A and AG-UI endpoints, and
  `SWITCHED_OFF` does not change; `deploy/OPERATIONS.md` (Kill switches)
  names `invocations` beside `holds` and `encryption` as having none.
- The handle ends after 15 minutes and on every event ADR 0040 lists,
  each with a unit test.
- Switching off `integrations` ends every external agent's open handles
  and, while it is off, `chat.Invocations` refuses new external
  invocations without membership; switching off `assistant` makes it
  refuse new hosted ones in channels the assistant is not in. Member
  deliveries (`accountReached`), mentions of member assistants and
  hosted answers in direct conversations of people wait in the paused
  queue and run once the module is on, as today. A refused
  invocation still posts the message, and its reply closes with
  `agentUnreachable`, which the asker sees, for external and hosted
  agents alike; `agentUnreachable` covers a switched-off module and an
  unreachable external agent, `disabled` still means only that the
  assistant is disabled, and the new `AnswerProblem` value is additive
  (ADR 0033); turning off the workspace switch for mention without membership
  ends every open handle of an external agent at once.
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
  asker's message until the remaining members agree. A consent kept
  for a hold after its member's erasure is marked erased and counts for
  the hold only, never as a yes (a test covers it).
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
