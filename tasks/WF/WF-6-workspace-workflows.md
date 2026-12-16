---
id: WF-6
title: Workspace workflows through a label
status: open
depends: [WF-2, WF-4, WF-5, WF-8]
---

ADR 0037, "Who creates, sees and runs" (scope `workspace`) and "A label
as a place". Admins write workflows whose place is a label: one
definition serves every channel with that label, and every run belongs
to one channel. A workspace workflow has no owner; it acts within what
admins may do, and the admin who wrote or enabled the version is the
one whose confirmations count.

Done when:

- Admins create, change and delete workflows of scope `workspace`
  (`workflow:admin-read`, `workflow:admin-write`); their place is a
  label, and a step's place is "the place", the run's channel.
- A trigger fires in each labelled channel by itself; a `schedule`
  starts one run per channel, spread over the queue. A channel that
  gets the label is served from then on; one that loses it starts no
  new run and its open runs finish.
- The limits on runs count per channel with that channel's values
  (WF-2); an assistant step is paid by the run's channel side
  (`billing.ResolvePayer`), and a billing refusal pauses the workflow in
  that channel only. Each run follows its channel's autonomy unless the
  workflow says `propose` (WF-4).
- The workflow does not pause with a person; a disabled account pauses
  it as `accountLost` as for any workflow.
- `listWorkflows` for a channel lists the workspace workflows that
  reach it with the label that brought them; its members see that it
  runs there, its owners see its runs.
- An encrypted channel is never a place, labelled or not.
- The web app: a channel's **Workflows** (WF-7) lists the workspace
  workflows its labels bring, each with the label; the admins' overview
  lists workspace workflows by label and creates and changes them in
  the editor (WF-8), whose place field offers labels; texts in
  English, German and Spanish, component tests on the mocks.
- Unit tests: two labelled channels, each with its own runs, limits and
  payer; a label taken off mid-run.
- `dev/unfinished.txt` no longer names workspace workflows.
