---
id: WF-13
title: A post for the person who started the run alone
status: open
depends: []
---

docs/explanation/workflows.md, "Steps" (`post`), for a 0.5.x release. The call step, the webhook trigger, the
webhook's message and its action URL shipped with #118; this is what is
left of WF-13.

Decided (Markus): the post reaches that person as a direct message from
the workflow's account. Chat has no later private answer to a command
(`module.SlashResult.Markdown` is synchronous), and a run posts later.

Done when:

- `post` with a recipient of "the person who started the run" (a
  command's or an answer's person) sends the text as a direct message
  from the workflow's own account to them, once per run and step; a run
  no person started (schedule, webhook, record) cannot choose it, which
  the check refuses at save.
- The catalog, the contract, the editor (en/de/es), the mocks and the
  handbook follow; `make lint test` passes.
