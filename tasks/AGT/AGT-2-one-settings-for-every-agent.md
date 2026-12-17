---
id: AGT-2
title: One set of operations for every agent, and the grant on an answer
status: open
depends: [AGT-1]
---

Step 2 of ADR 0040, the part that is left. Settings → Agents,
Administration → Agents (with the switch, the caps and the log), the
channel's Agents tab, the hosted section's links, `/connect`, the
proposal cards and the external agent's record without hosted-only
controls are done. Every function is an API operation (AI first), the
old operations stay beside the new ones (ADR 0033), and the mocks are
updated.

Done when:

- **One set of operations** lists and reads every agent, whatever its
  runtime, with its addressing, context grant, runtime and whether a log
  exists; `listAssistants`, `/me/service-accounts` and
  `listUsers?kind=service` stay beside it, and the Agents pages read it.
- An answer of an agent that is no member shows a **"read: …"** line
  naming its grant: the reply's grant is in the contract (an optional
  field on the answer), chat serves it to the conversation's readers,
  and a web test checks the line in en, de and es.
- The mention picker's refusal of a guest is checked by a web test, not
  only by the invocations module's `TestOnlyAMemberWhoIsNoGuestAsks`.
