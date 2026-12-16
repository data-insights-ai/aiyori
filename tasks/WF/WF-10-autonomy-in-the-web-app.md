---
id: WF-10
title: Autonomy in the web app
status: open
depends: [WF-4, WF-7]
---

ADR 0037 and ADR 0038, "Autonomy": the screens for WF-4's settings and
marks. Design-system components, texts in English, German and Spanish,
WCAG 2.2 AA, at 320 px, the mocks updated.

Done when:

- The channel's settings show its autonomy, `act` or `propose`, with one
  sentence on what each means; owners change it, members read it, and
  a workspace held to `propose` shows the choice locked with the
  reason.
- Admins set the workspace's default and the hold to `propose` in the
  workspace settings.
- A workflow's page (WF-7) shows its own setting, which its managers
  change.
- In the record and the channel an entry by automation shows "by
  workflow X" or "by assistant Y", whether it is in effect or a
  proposal, and for a proposal from foreign input where its URL or
  mention came from; whoever may post reverts or deletes it, accepts
  or rejects a proposal, from the entry itself.
- Changes arrive by events; the browser does not poll.
- Component tests: owner and member views, the locked choice, an entry
  in effect and a proposal from foreign input.
- `dev/unfinished.txt` no longer names autonomy.
