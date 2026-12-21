---
id: WF-16
title: The upgrade copies integrations, event rules and recurring tasks into workflows
status: open
depends: [WF-13, WF-14, WF-15]
---

docs/explanation/workflows.md, "Integrations, event rules and recurring tasks become
workflows" and "Rollback widens nothing". One engine from 0.5.0 on, with
no step of the operator's.

Design (agreed): a copied workflow's `webhook` trigger and `call`
endpoint keep pointing at the integration's existing row in
`integrations.integrations`: the same URL, token hash and salt, so the
same signing secret (`INTEGRATION_KEY` and that row's salt). Rotating,
pausing or deleting the workflow writes that row, so v0.4.9 honours it
after a rollback. New workflows' endpoints are rows of a new kind; the
kind check is widened `NOT VALID` with a `-- widens:` line.

Done when:

- The upgrade copies every incoming and outgoing webhook, slash
  command, event rule and recurring task into a workflow (ADR 0037's
  table): incoming webhook → `webhook` → `post` of the payload, its
  answers to the action URL; outgoing webhook → `message` → `call` →
  `post` of an answer in the thread; slash command → `command` (the same
  name) → `call` → `post`, in the channel or for the caller alone; event
  rule `message`, `file`, `member` → that trigger → `agent`; event rule
  `question`, `actionItem` → `recordChanged` (overdue after its minutes)
  → `remind`; recurring task → a person's workflow, `schedule` →
  `agent` in their direct conversation.
- Nothing outside notices: URLs, tokens, payloads and signatures stay.
- Who it acts for: a channel owner's integration becomes a channel
  workflow owned by its creator and pauses as that webhook paused; one
  an admin made is owned by that admin and may call internal hosts. An
  integration's account becomes its workflow's and keyless: a key an
  admin issued to it authenticates nothing from 0.5.0 on.
- Expand-only: new rows and one nullable "copied" column on each old
  table; from 0.5.0 on only workflows fire, and v0.4.9 ignores the
  column and fires its own rows after a rollback.
- A rollback widens nothing: the upgrade revokes every key and grant of
  an integration's account as v0.4.9 honours them (`revoked_at`), and
  rotating, disabling or deleting a copied workflow writes the same to
  the old integration's, rule's or task's row (token hash, paused,
  deleted); a test for each.
- An integration test upgrades a v0.4.9 database with each kind and
  delivers through the copies; a reviewer's SHIP (migration,
  security-relevant).
