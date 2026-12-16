---
id: WF-7
title: Workflows in the web app - lists, run view and the policy
status: open
depends: []
---

ADR 0037, "Authoring" and "Audit and observability". The web app has
the workflows' queries and realtime keys but no page. This ticket shows
what exists; the editor is WF-8. Design-system components, texts in
English, German and Spanish, WCAG 2.2 AA, at 320 px; the browser never
polls (`workflow.changed`, `workflow_run.changed`).

Done when:

- A channel's settings have **Workflows**: the channel's workflows (and,
  once WF-6 is merged, the workspace workflows its labels bring, with
  the label), each with its state, owner, pause reason, enable, disable,
  delete, resume and start for a `command` trigger. Members read it;
  managers act.
- A workflow's runs: trigger, each step's state, times, error code,
  cost and links to its messages, as the list of steps with each step's
  state; managers cancel and retry a run.
- The admins' overview lists every workflow of the workspace with its
  channel and owner, and edits the workflow policy
  (`getWorkflowPolicy`, `setWorkflowPolicy`, 409 shown as a conflict).
- The notices `workflowPaused` and `workflowRunFailed` lead to the
  workflow or the run.
- Component tests on the mocks; a visual check at 320 px and with the
  keyboard.
