---
id: AGT-3
title: Outgoing webhooks and slash commands as triggers on an agent
status: open
depends: [AGT-2]
---

Step 3 of ADR 0040. An outgoing webhook and a slash command become
triggers on their integration's agent, which has runtime `none`, instead
of participants of their own. Each firing is an invocation of that agent
with its trigger and today's payload, never an envelope, in the shared
log. It is limited in hops like every other and, like a delivery to a
member, not capped, so existing integrations do not change.

Done when:

- Existing outgoing webhooks and slash commands keep working with their
  payloads unchanged (ADR 0033), each attached to a `none` agent by a
  data migration that only adds.
- Each firing is an invocation with asker, conversation, trigger and
  outcome, visible as ADR 0040 says, and sends no `accountInvoked`.
- Admin → Commands and the channel's **Integrations** tab show outgoing
  webhooks and commands as triggers on an agent; meeting feeds stay as
  they are.
- The integrations explanation and admin pages describe triggers on an
  agent.
