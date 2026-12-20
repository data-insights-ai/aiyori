---
id: TPL-9
title: The Onboarding buddy template, with the channel's description and record
status: open
depends: [TPL-10]
---

docs/explanation/templates.md, "Shipped templates", in its 0.5.x form: it welcomes with the
channel's description and record, without a `document` part; the
channel's document and its purpose section come in 0.6.0.

Done when:

- The definition has an `assistant` part (new or existing), a
  `membership` part and the parameter `channel`, with texts in English,
  German and Spanish.
- Its workflow: `member`; `assistant` welcomes the new person with the
  channel's name, topic and record (entries in effect) and answers
  their questions in that thread.
- The definition has no `document` part and its instruction reads no
  document.
- It passes `validateAssistantTemplate` in the shipped-definitions test.
- A module test applies it with example values, and a person who joins
  gets one welcome in a thread; a second join of the same person starts
  nothing.
