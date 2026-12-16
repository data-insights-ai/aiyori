---
id: WF-1
title: The policy's limits on steps, branches, schedule intervals and data per run
status: open
depends: []
---

ADR 0037, "Limits". The workspace's workflow policy holds the workflows
per channel, the runs per hour and at once, the failed runs in a row and
the depth; four limits of the table are missing. Each is a default an
admin changes in `setWorkflowPolicy`, under a ceiling of the operator
(`WORKFLOWS_MAX_*`, `Effective`), and the contract, the mocks and the
workflows README name it.

Done when:

- The policy holds the steps per definition (default 100), the branches
  per `parallel` (5), the shortest interval of `schedule` and `repeat`
  (5 minutes) and the data per run (1 MiB), each capped by its
  `WORKFLOWS_MAX_*` ceiling, documented in
  `docs/reference/configuration.md`.
- `validateWorkflow` returns these limits in `allowed` and reports a
  definition with more steps or a `schedule` with a shorter interval as
  a problem on the field; `createWorkflow` and `updateWorkflow` refuse
  it. The branches per `parallel` and the interval of `repeat` are
  checked when those kinds arrive in 0.6.0; until then the policy only
  holds their values.
- A run whose data (trigger values and step results) would pass the
  limit fails with its own error code, and the step that produced the
  data names it in `getWorkflowRun`.
- Unit tests cover the steps, the `schedule` interval and the data per
  run each at its value and one past it, and every ceiling over a
  policy that asks for more.
- `dev/unfinished.txt` no longer names the policy's limits on steps,
  branches, schedule intervals and data per run.
