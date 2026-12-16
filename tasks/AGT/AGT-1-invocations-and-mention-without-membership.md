---
id: AGT-1
title: Invocations, context grants and mention without membership
status: open
depends: []
---

Step 1 of ADR 0040. The `agents` module gets its schema: invocations,
read handles, conversation policies and yeses, switches, notices and the
envelope opt-in. Chat calls `chat.Invocations` in the message's
transaction, and `chat.Access` carries the invocation's grant instead of
`AnswersIn`. Hosted runs and account webhook deliveries are written as
invocations too; `runtime` is derived and added to `User`.

Done when:

- An external agent with the envelope opt-in, mentioned where it is no
  member and the workspace switch is on, gets an `invocation` envelope
  (versioned in `api/modules/integrations.yaml`), reads only its grant
  with the read handle and its own key or OAuth grant, and answers into
  the reply.
- A person's agent is invocable only where its owner is a member; its
  grant is capped by what asker and owner read.
- A guest cannot mention an agent that is no member (picker and check);
  an encrypted conversation refuses every runtime.
- The handle ends after 15 minutes and on every event ADR 0040 lists,
  each with a unit test.
- Message depth follows ADR 0040; past `chat.MaxAgentDepth` an
  invocation is refused for every runtime.
- `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`,
  `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR` and
  `AGENT_INVOCATION_RETENTION` are in `docs/reference/configuration.md`.
- Channel policy changes post a system message and show the banner;
  direct and group yeses, later members and withdrawal work as ADR 0040
  says; the notice shows on first use and on a new host; the badge
  names the runtime and the log.
- The log is visible as ADR 0040 says, kept under legal holds, and in
  both people's exports.
- The migrations are expand-only, `make api-breaking` passes, and
  `docs/explanation/security.md` and `assistants.md` describe the new
  state.
