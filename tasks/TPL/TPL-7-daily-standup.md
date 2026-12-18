---
id: TPL-7
title: The Daily standup template
status: open
depends: [TPL-10]
---

ADR 0039, "Release plan". A shipped template: an assistant, its
membership in the chosen channel, and a `channel` workflow. Its
definition ships already
(`internal/modules/templates/definitions/daily-standup.yaml`) and passes
`validateAssistantTemplate` in the shipped-definitions test; what is
left needs applying.

Done when:

- A module test applies it with example values and the workflow, run by
  the engine with a moved clock, posts the questions and then the
  assistant's summary in the thread.
- The assistant part works as a new or an existing assistant, the
  workflow's assistant step naming the one applied.
