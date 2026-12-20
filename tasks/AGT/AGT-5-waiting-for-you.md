---
id: AGT-5
title: One list of what waits for a person's yes
status: open
depends: []
---

Five lists with five APIs wait for a person today: message proposals
(`/message-proposals`), skill proposals (`/skill-proposals`), tool calls
to confirm (`/assistant-confirmations`), proposed entries of a channel's
record (`/channel-entries/{id}/confirmation`) and workflows an agent
proposed (from 0.7.0, `propose_workflow`, ADR 0037). A person should not need to know where an agent or a workflow
left something for them. Part of the 0.5.0 break.

Done when:

- One collection, `/proposals`: `listProposals` (the caller's, oldest
  first, filter by kind and channel), `getProposal`, `acceptProposal`
  (with the kind's edits) and `rejectProposal`. Each proposal has a
  kind (`message`, `skill`, `toolCall`, `recordEntry`; `workflow` comes
  with `propose_workflow`),
  who proposed it (agent or workflow), where, and since when. The five
  old operations are gone (`BREAKING CHANGE`, naming the new one).
- Each owning module keeps its data and its rules (who may decide, what
  an accept does); the list is read through ports defined where it is
  used, the decision dispatched to the owning module.
- A workflow's `ask` step is listed too, linking to its message; it is
  answered there, not accepted.
- Web app: one **Waiting for you** in Activity with a count, each item
  deciding in place; the old places link there. One realtime event
  refreshes it. Texts in en/de/es.
- Mocks, handbook, `CHANGELOG.md` follow; `make lint test` passes; a
  reviewer's SHIP.
