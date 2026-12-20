---
id: TPL-8
title: The Support triage template, from the record
status: open
depends: [TPL-10, WF-4]
---

docs/explanation/templates.md, "Shipped templates", in its 0.5.x form: it answers from the
record only; the channel's document joins in 0.6.0.

Done when:

- The definition has an `assistant` part (new or existing), a
  `membership` part and the parameters `channel`, the `people` who may
  be named to take a request and whether to add an action item
  (`choice`), with texts in English, German and Spanish.
- Its workflow: `message` in the channel; `assistant` classifies the
  request, names who takes it and suggests an answer from the channel's
  record (entries in effect, with their `by`); optional `entry` for an
  action item, which follows the channel's autonomy (WF-4).
- The instruction reads no document and the definition has no
  `document` part.
- It passes `validateAssistantTemplate` in the shipped-definitions test.
- A module test applies it with example values, and a person's message
  starts a run that posts the assistant's answer and, when chosen, adds
  the action item.
