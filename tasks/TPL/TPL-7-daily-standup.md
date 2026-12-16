---
id: TPL-7
title: The Daily standup template
status: open
depends: [TPL-10]
---

ADR 0039, "Release plan". A shipped template: an assistant, its
membership in the chosen channel, and a `channel` workflow.

Done when:

- The definition has an `assistant` part (new or existing), a
  `membership` part and the parameters `channel`, `weekdays`,
  `timeOfDay` of the questions and of the summary, `timeZone` and the
  questions (`text`), with texts in English, German and Spanish.
- Its workflow: `schedule` on the chosen weekdays and time, `post` the
  questions in the channel, `wait` until the chosen time, `assistant`
  summarizes that thread's answers and blockers.
- It passes `validateAssistantTemplate` in the shipped-definitions test.
- A module test applies it with example values and the workflow, run by
  the engine with a moved clock, posts the questions and then the
  assistant's summary in the thread.
