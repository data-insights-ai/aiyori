---
id: WF-13
title: A post for the person who started the run alone
status: open
depends: [WF-11]
---

ADR 0037, "Steps" (`post`). The call step, the webhook trigger, the
webhook's message and its action URL are in; what is left needs a
capability chat lacks: a command's private answer is today only the
synchronous `module.SlashResult.Markdown`, and a run posts later.

Done when:

- `post` for the person who started the run alone (a private command's
  answer), however chat lets a later message reach one person only
  (decided first: an ephemeral message in chat, or a direct message from
  the workflow's account).
- The catalog, the contract, the editor (en/de/es), the mocks and the
  handbook follow; `make lint test` passes.
