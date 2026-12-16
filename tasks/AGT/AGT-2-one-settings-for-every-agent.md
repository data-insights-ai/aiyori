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
for an external agent.

Done when:

- One page lists and edits every agent the person or admin may manage,
  in English, German and Spanish, WCAG 2.2 AA.
- Every function of that page is an API operation (AI first), the old
  operations stay beside the new ones (ADR 0033), and mocks are updated.
- An external agent's settings show no hosted-only control (a web test
  checks it).
