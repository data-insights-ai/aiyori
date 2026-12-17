---
id: WF-4
title: Autonomy in the back end - an entry step waits for its decision, the assistant reads who wrote an entry
status: open
depends: []
---

ADR 0037, "Autonomy", and ADR 0038, "Autonomy" (the record's part;
documents follow in 0.6.0). The settings (workspace default and hold,
channel, workflow), `inEffect`, `by` and `foreignInput` on entries, and
the entry step's and `propose_entries`' choice between an entry in
effect and a proposal are built: `memory.ForeignInput` decides foreign
input, `record.decide` the autonomy. Automation acts only for a person
who may post in the channel now. A person undoes an entry in effect by
deleting it. What is left: the waiting `entry` step and what the
assistant reads of the record. The screens are WF-10.

Done when:

- An `entry` step that is set to wait waits, without a process, until
  its proposal is accepted or rejected (or its deadline), and its result
  is `accepted` or `rejected`; an entry in effect does not wait. Memory
  emits the decision as an event the engine hears.
- An assistant reads the entries in effect with their `by` and whether
  a person confirmed them, as material (`reading.Remembrance`).
- Unit tests:
  - a waiting `entry` step resumes on accept, on reject and at its
    deadline;
  - a run reads an entry in effect that no person confirmed as such.
