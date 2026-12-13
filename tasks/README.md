# Tasks

Open work, grouped by epic like an issue tracker. One file per ticket:
`tasks/<epic>/<ID>-<slug>.md`. IDs are the epic's prefix and a number
(`WEB-3`) and are never reused.

```markdown
---
id: WEB-3
title: Sidebar sections and switching
status: open        # open | in-progress | blocked
depends: []
---

What and why, then "Done when" with checkable points.
```

Rules:

- A finished ticket is **deleted** in the change that finishes it; git keeps
  the history. No "done" status.
  A `depends` entry whose ticket file no longer exists is done.
- A ticket describes the current plan. When the plan changes, rewrite the
  ticket; do not add notes below it.
- Decisions that are postponed on purpose go to `BACKLOG.md`, not here.
- Each epic is a folder with its prefix. What belongs in rho-kit or the
  design system is an issue in that repository, not a ticket here. What
  each release holds is in `CHANGELOG.md`.
