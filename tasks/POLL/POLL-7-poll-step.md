---
id: POLL-7
title: The workflow step poll asks the channel
status: open
depends: [POLL-1]
---

ADR 0037, "Steps", and ADR 0038, "In a workflow": the step `poll` is a
`post` with a poll that waits for `poll.closed`. The engine counts
nothing itself. It is in 0.5.0's step kinds; the trigger `poll` comes
in 0.6.0.

Done when:

- `listWorkflowKinds` lists `poll` with the poll's fields and the result
  (options, counts, winner or tie); `validateWorkflow` checks it.
- The step posts the poll as the workflow's account, as a `post` does,
  and waits without a process until `poll.closed` wakes the run by the
  message, or until its deadline.
- The result is read from chat's poll at closing; a later step reads
  the winner or the tie.
- A job that runs twice posts one poll (the step's effect id).
- The workflows README lists the step; unit tests for the wake, the
  tie and the deadline.
