---
id: AGT-3
title: Outgoing webhooks and slash commands as triggers on an agent
status: open
depends: [AGT-2]
---

Step 3 of ADR 0040. An outgoing webhook and a slash command become
triggers of an agent instead of participants of their own, and each
firing is an invocation in the shared log, capped and limited in hops
like every other.

Done when:

- Existing outgoing webhooks and slash commands keep working with their
  payloads unchanged (ADR 0033), each attached to an agent by a data
  migration that only adds.
- Each firing is an invocation with asker, conversation, trigger and
  outcome, visible as ADR 0040 says.
- The integrations explanation and admin pages describe triggers on an
  agent.
