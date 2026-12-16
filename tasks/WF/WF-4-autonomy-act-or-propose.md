---
id: WF-4
title: Autonomy - automation's entries count at once or wait for a person
status: open
depends: []
---

ADR 0037, "Autonomy", and ADR 0038, "Autonomy" (the record's part;
documents follow in 0.6.0). A channel's autonomy is a setting of the
conversation in chat, `act` (default) or `propose`, which `memory`,
`assistant` and `workflows` read; a workflow has its own, and
`propose` on either wins. Today an `entry` step and `propose_entries`
always propose. With `act`, an entry by automation counts at once,
marked with its `by`, and a person undoes it. Contract, generated code,
mocks, texts in English, German and Spanish, WCAG 2.2 AA.

Done when:

- A channel's owners set its autonomy; admins set the workspace's
  default with `updateWorkspaceSettings` and may hold every channel to
  `propose` there. A workflow's managers set the workflow's own.
- Entries get `inEffect` and `by` (a person, or an assistant or
  workflow with its run): a confirmed entry is in effect, and so is one
  by automation in an `act` channel while its `state` stays `proposed`.
  Only a person makes an entry `confirmed`; `state` keeps its meaning.
- An `entry` step and `propose_entries` write an entry in effect or a
  proposal by the autonomy that applies (the channel's, and the
  workflow's for a step), and the step's result says which. A message
  is posted either way.
- An entry by automation in effect shows "by workflow X" or "by
  assistant Y" in the record and the channel, and whoever may post
  there reverts or deletes it from the entry.
- An assistant reads the entries in effect with their `by` and whether
  a person confirmed them, as material.
- The migration only expands; rolled back to 0.4, an entry by
  automation shows as a proposal.
- Unit tests: each combination of the channel's and the workflow's
  setting; a workspace held to `propose` overrides a channel's `act`.
- `dev/unfinished.txt` no longer lists autonomy.
