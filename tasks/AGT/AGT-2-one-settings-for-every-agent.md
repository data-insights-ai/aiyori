---
id: AGT-2
title: One settings page and one set of operations for every agent
status: open
depends: [AGT-1]
---

Step 2 of ADR 0040. Assistants and service accounts are managed as
agents: one settings page and one set of operations with addressing,
context grant, runtime and the invocation log. The web app never shows a
hosted-only control (taint, confirmations, trust rules, held answers)
for an external agent. Texts in English, German and Spanish, WCAG 2.2
AA; every function is an API operation (AI first), the old operations
stay beside the new ones (ADR 0033), and the mocks are updated.

Done when:

- **Settings → Agents** replaces Settings → AI → Assistants
  (`settings/ai/assistants`) and Settings → Security → Service
  accounts, and the old paths lead there.
- **Admin → Agents** replaces Admin → AI → Assistants and Admin →
  Organization → Service accounts, with the workspace switch, the caps
  and the invocation log.
- The channel details' **AI** tab is **Agents**: the agents that are
  members, the conversation's policy, and who said yes. It has a `shown`
  rule of its own: it shows in direct and group conversations that are
  not encrypted too, where today's AI tab hides (not integrable), since
  consent is given, seen and withdrawn there (a web test checks both).
- Skills, skill proposals, rules, AI keys, connectors (personal and
  catalog) and instructions stay on their pages and are linked from an
  agent's hosted section.
- API keys stay in the person's settings.
- `/connect` shows the agent with its runtime and the envelope opt-in.
- Admin → Commands and the channel's **Integrations** tab are unchanged
  in this step (triggers come in AGT-3); meeting feeds stay.
- The mention picker offers agents that are no member only where ADR
  0040 admits them, and never to a guest.
- Badges name the runtime and that a log exists.
- The notice names the destination host on first use and again when it
  changes.
- The channel banner says which outside agents read more than the
  asker's message.
- An answer of an agent that is no member shows a "read: …" line naming
  its grant.
- Proposal cards of external agents say that the text comes from the
  outside tool.
- An external agent's settings show no hosted-only control (a web test
  checks it).
