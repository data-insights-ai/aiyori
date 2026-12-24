---
id: TPL-9
title: The Onboarding buddy template, with the channel's description, record and document
status: open
depends: [TPL-10]
---

docs/explanation/templates.md, "Shipped templates".

Done when:

- The definition has an `assistant` part (new or existing), a
  `membership` part and the parameter `channel`, with texts in English,
  German and Spanish.
- Its workflow: `member`; `assistant` welcomes the new person with the
  channel's name, topic, record (entries in effect) and document and answers
  their questions in that thread.
- A `document` part with `section: purpose` writes the channel's purpose,
  a text parameter, when that section is empty.
- It passes `validateAgentTemplate` in the shipped-definitions test.
- A module test applies it with example values, and a person who joins
  gets one welcome in a thread; a second join of the same person starts
  nothing.
