---
id: WF-16
title: The upgrade copies slash commands into workflows
status: open
depends: [WF-13]
---

ADR 0037, "Integrations, event rules and recurring tasks become
workflows". The upgrade copies incoming and outgoing webhooks, event
rules and recurring tasks already (`internal/modules/workflows/internal/copies/`,
the trigger in migration `00026_copies.sql`). Slash commands are left:
they still run as integrations.

Open decision (Markus): a slash command works in every channel, but a
workflow's `command` trigger fires only in its own channel, and a
workspace workflow reaches channels only by label. A copy needs either a
workspace workflow on a label every channel has, or a trigger that
fires workspace-wide.

Done when:

- The upgrade copies every slash command into a workflow: `command`
  (the same name) → `call` → `post`, in the channel or for the caller
  alone (WF-13), answering at once where the command answered at once.
- Nothing outside notices: the command's name, URL, payload and
  signature stay.
- Disabling, deleting or rotating the copy writes the old row, as for
  webhooks (the trigger and `rotateCopied`); a test for each.
- The upgrade's integration test (`internal/app/upgrade_integration_test.go`)
  seeds a command and runs it through its copy.
