---
id: WF-8
title: The list editor
status: open
depends: [WF-7]
---

ADR 0037, "Authoring": a form-based list, not a canvas. "When" (the
trigger) and "Then" (the steps) are cards in one column; each card is a
form built from `listWorkflowKinds`' JSON Schema with design-system
fields, so a new kind needs no change to the editor. Texts in English,
German and Spanish, WCAG 2.2 AA.

Done when:

- Managers create a workflow and change one from the channel's
  Workflows, and admins a workspace workflow from the overview; saving
  is `createWorkflow` or `updateWorkflow` with the version read (409
  shown as a conflict with a reload).
- Every trigger and step kind of the catalog has its form; a kind the
  editor does not know is shown read-only, not dropped.
- `condition` (and later `parallel` and `repeat`) show their steps
  indented under a heading ("Branch 2 of 3"); steps move with "Move up"
  and "Move down" buttons; no drag.
- A value of the trigger or an earlier step is chosen from a picker
  that writes `{{trigger.x}}` or `{{steps.<id>.x}}`; place, person and
  assistant fields take only ids or the engine's whole values.
- `validateWorkflow` runs while editing and marks each problem on its
  field; what the policy allows (`allowed`) limits the offered kinds.
- It works at 320 px, with the keyboard alone and with a screen reader
  in reading order.
- Component tests for each field type from the schema, the move
  buttons and a problem on a nested step.
- `dev/unfinished.txt` no longer lists the editor.
