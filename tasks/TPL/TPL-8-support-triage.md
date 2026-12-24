---
id: TPL-8
title: The Support triage template, from the record and the channel's document
status: open
depends: [TPL-10, WF-4]
---

docs/explanation/templates.md, "Shipped templates".

Done when:

- The definition has an `assistant` part (new or existing), a
  `membership` part and the parameters `channel`, the `people` who may
  be named to take a request and whether to add an action item
  (`choice`), with texts in English, German and Spanish.
- Its workflow: `message` in the channel; `assistant` classifies the
  request, names who takes it and suggests an answer from the channel's
  record (entries in effect, with their `by`) and the channel's document,
  which its instruction tells it to read; optional `entry` for an
  action item, which follows the channel's autonomy (WF-4).
- It passes `validateAgentTemplate` in the shipped-definitions test.
- A module test applies it with example values, and a person's message
  starts a run that posts the assistant's answer and, when chosen, adds
  the action item.
