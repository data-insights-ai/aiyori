---
id: WF-4
title: Autonomy in the back end - an entry step waits for its proposal's decision
status: open
depends: []
---

ADR 0037, "Autonomy", and ADR 0038, "Autonomy" (the record's part;
documents follow in 0.6.0). The settings, entries in effect with `by`
and `foreignInput`, the entry step's and `propose_entries`' choice
between an entry in effect and a proposal, and the assistant reading
which entries a person confirmed are built. What is left is the waiting
`entry` step. The screens are WF-10.

Done when:

- An `entry` step that is set to wait waits, without a process, until
  its proposal is accepted or rejected (or its deadline), and its result
  is `accepted` or `rejected`; an entry in effect does not wait. Memory
  emits the decision as an event the engine hears.
- Unit tests: a waiting `entry` step resumes on accept, on reject and at
  its deadline.
