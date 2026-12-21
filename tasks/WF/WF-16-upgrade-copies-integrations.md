---
id: WF-16
title: Slash commands are copied, and a copied incoming webhook answers as before
status: in-progress
depends: []
---

ADR 0037, "Integrations, event rules and recurring tasks become
workflows". The upgrade already copies incoming and outgoing webhooks,
event rules and recurring tasks (`internal/modules/workflows/internal/copies/`):
held back until the source is marked, retired through the modules on
every disable and delete path and settled each round. Markus decided
(PR #121) that nothing outside notices. Two parts are left.

Done when:

- **Incoming webhooks answer as in 0.4.9.** A post to a copied incoming
  webhook's URL answers `201` with the message, synchronously, and
  `threadRootId`, files (fetched under the egress rules), `username` and
  `icon_emoji` (where the webhook allows overrides) work as before. The
  webhook trigger's leading `post` step with `message: webhook` runs in
  the request. Today the legacy route
  (`internal/modules/integrations/internal/httpapi/endpoint.go`, `serve`)
  hands the body to the workflow and answers `202`. The 0.4.9 behaviour
  to reproduce is in `webhooks.Receive` (`incoming.go`). The CHANGELOG's
  Breaking entry for this goes once it is done.
- **Slash commands are copied.** A workspace workflow's `command`
  trigger gets an "every channel" place, for workspace workflows made by
  an admin only, as 0.4.9's commands are. Each registered command
  (`kind = 'command'`) is copied into one, `command` (the same name) →
  `call` → the answer. The answer matches 0.4.9's `registered.Run` and
  `answer` exactly, synchronously from the outside server's response:
  - privately to the caller for a private command, an empty answer or a
    direct conversation
  - otherwise in the channel as the command's account, which joins on
    its first answer
  - in the caller's thread

  Add the step or option that needs (the reply comes from the call's
  answer). WF-13's private post goes only if this covers it.
- Rollback for commands as for webhooks: `RetireCopy` covers
  `kind = 'command'`, rotation writes the old row, with a test for each.
- The upgrade's integration test (`internal/app/upgrade_integration_test.go`)
  posts through the old incoming URL and gets `201` with the message, and
  seeds a command and runs it through its copy.
- Docs follow: the module READMEs, `deploy/OPERATIONS.md` and the
  CHANGELOG. Then a fresh reviewer's SHIP.
