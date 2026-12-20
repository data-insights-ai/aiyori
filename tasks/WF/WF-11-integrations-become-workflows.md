---
id: WF-11
title: Integrations, event rules and recurring tasks become workflows
status: open
depends: []
---

docs/explanation/workflows.md, "Integrations, event rules and recurring tasks become
workflows" and "Releases" (0.5.0). Two things act without being a
person: agents and workflows. Part of the 0.5.0 break.

Done when:

- Triggers `webhook` (the workflow's own URL with a secret token) and
  `recordChanged`; step `call` (signed, URL in the step, bearer token
  sealed to it, internal hosts only for an admin's or a workspace
  workflow, retries); `post` for the starter alone and with a webhook
  payload's message, its answers to a URL; a person's workflows.
- Step kinds renamed: `assistant` → `agent`, `entry` → `record`;
  trigger `record` → `recordChanged`. Labels say what a step does
  ("Ask an agent", "Post a message", "Ask people and wait", "Start a
  poll", "If … otherwise", "Add to the record", "Remind someone"; "On a
  schedule", "When a message is posted", "When someone joins", "When
  started with a command"), each with a line in the step picker.
- The upgrade copies every incoming and outgoing webhook, slash
  command, event rule and recurring task into a workflow with no step
  of the operator's; URLs, tokens, payloads and signatures stay (the
  signing secret derived from the integration's id). Expand-only: a
  nullable "copied" column; v0.4.9 fires its own rows after a rollback.
  An integration's account becomes its workflow's and keyless.
- A rollback widens nothing (ADR 0037): the upgrade revokes the keys
  and grants of integrations' accounts as v0.4.9 honours them
  (`revoked_at`), and rotating, disabling or deleting a copied workflow
  writes the same to the old row; a test for each.
- The operations of event rules, recurring tasks and the integrations'
  webhooks and commands are gone (`BREAKING CHANGE`); the channel's
  Integrations tab and Admin → Commands go into the lists of
  workflows.
- `docs/explanation/security.md` (integrations post as workflows),
  `deploy/OPERATIONS.md`, the mocks, texts in en/de/es and
  `CHANGELOG.md` ([Unreleased], Breaking) follow.
- An integration test upgrades a v0.4.9 database with each kind and
  delivers through the copies; a reviewer's SHIP (migration).
