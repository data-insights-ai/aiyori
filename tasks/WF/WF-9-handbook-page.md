---
id: WF-9
title: The handbook page on workflows
status: open
depends: [WF-1, WF-2, WF-3, WF-6, WF-8, WF-10]
---

The handbook has no page on workflows. It says, in English, what a
person, a channel's owner and an admin do with workflows in 0.5.0, and
links the ADR for the reasons.

Done when:

- A how-to page under `docs/how-to/use/` describes creating a channel's
  workflow in the editor, each trigger and step kind of 0.5.0, the
  values between steps, starting a `command` workflow, reading runs,
  pauses and their causes, the channel's limits and retention, and
  autonomy.
- The admins' part (`docs/how-to/administer/`): the policy and its
  limits, labels and workspace workflows, the workspace's autonomy
  default.
- Both are in `docs/.vitepress/nav.ts` and linked from
  `docs/README.md`'s Use and Administer lists; `docs/explanation/product.md`
  names workflows.
- `make docs` passes.
- `dev/unfinished.txt` no longer has the workflows line; a release is
  no longer refused by it.
