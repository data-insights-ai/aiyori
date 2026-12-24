---
id: TPL-12
title: The Incident companion template
status: open
depends: [WF-18]
---

`docs/explanation/templates.md` ("Shipped templates"). Planned for
0.6.0. It needs two things of WF-18: the step `repeat` with
`untilPressed` and the `post` step's `buttons`.

Done when:

- The definition has the parts agent, membership, workflow, skill
  `postmortem` (the outline of `docs/reference/postmortem-template.md`)
  and document (the postmortem's outline), with texts in English, German
  and Spanish.
- Its workflow: `command`, or `message` with the chosen words; `agent`
  writes the timeline from the thread; `repeat` asks for a status update
  until someone presses the button that ends it; `agent` drafts the
  postmortem.
- It passes `validateAgentTemplate` in the shipped-definitions test, and
  a module test applies it with example values.
