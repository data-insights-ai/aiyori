---
id: WF-4
title: Autonomy in the back end - automation's entries count at once or wait for a person
status: open
depends: []
---

ADR 0037, "Autonomy", and ADR 0038, "Autonomy" (the record's part;
documents follow in 0.6.0). A channel's autonomy is a setting of the
conversation in chat, `act` (default) or `propose`, which `memory`,
`assistant` and `workflows` read; a workflow has its own, and
`propose` on either wins. Today an `entry` step and `propose_entries`
always propose. With `act`, an entry by automation counts at once,
marked with its `by`, and a person undoes it; an entry that carries
foreign input waits for a person whatever the setting. Contract,
generated code and mocks together; the screens are WF-10.

Done when:

- A channel's owners set its autonomy through an operation; admins set
  the workspace's default with `updateWorkspaceSettings` and may hold
  every channel to `propose` there. A workflow's managers set the
  workflow's own with `updateWorkflow`.
- Entries get `inEffect` and `by` (a person, or an assistant or
  workflow with its run): a confirmed entry is in effect, and so is one
  by automation in an `act` channel while its `state` stays `proposed`.
  Only a person makes an entry `confirmed`; `state` keeps its meaning.
- An `entry` step and `propose_entries` write an entry in effect or a
  proposal by the autonomy that applies (the channel's, and the
  workflow's for a step), and the step's result says which. A message
  is posted either way.
- An entry by automation from foreign input is a proposal in an `act`
  channel too, and names where the URL or mention came from (ADR 0038,
  "Foreign input does not act unseen"): its URLs and mentions are
  compared with the material of the run that wrote it (the trigger's
  payload, the messages it read, tool results, files, relayed text),
  URLs after normalising (scheme and host in lower case, no fragment,
  no trailing slash), and an action item's owner chosen by automation
  counts as a mention.
- An `entry` step that is set to wait waits, without a process, until
  its proposal is accepted or rejected (or its deadline), and its result
  is `accepted` or `rejected`; an entry in effect does not wait. Memory
  emits the decision as an event the engine hears.
- An entry by automation in effect is marked with its `by`, and whoever
  may post in the channel reverts or deletes it; an assistant reads the
  entries in effect with their `by` and whether a person confirmed
  them, as material.
- The migration only expands; rolled back to 0.4, an entry by
  automation shows as a proposal.
- Unit tests:
  - each combination of the channel's and the workflow's setting;
  - a workspace held to `propose` overrides a channel's `act`;
  - in an `act` channel, a run of a `message` trigger whose `assistant`
    step read a message an incoming webhook's account posted, and whose
    `entry` step writes the assistant's answer carrying that message's
    URL, writes a proposal naming the webhook's message; the same entry
    without the URL is in effect (the `message` trigger fires only on a
    person's message, so the webhook's message reaches the run as
    material it read);
  - `propose_entries` with a URL from a tool result is a proposal;
  - the same URL, also in a member's message the run read (differing
    only in the host's case, a fragment or a trailing slash), is in
    effect;
  - a mention taken from a file is a proposal;
  - `propose_entries` with an action item whose owner is named only in
    a tool result, and one whose owner is named only in a file, are
    proposals;
  - a waiting `entry` step resumes on accept, on reject and at its
    deadline.
