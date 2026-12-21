---
id: WF-17
title: The operations of integrations, event rules and recurring tasks go
status: open
depends: [WF-16]
---

docs/explanation/workflows.md, "The operations go" (0.5.0, with the agents' break of ADR
0040).

Done when:

- `/agent-event-rules`, the recurring tasks' operations and the
  integrations' webhook and command operations are gone, with their MCP
  tools; the commit is marked `!` with `BREAKING CHANGE` naming the
  workflow operation a client calls instead of each. Follow-ups an
  assistant set itself and connectors' long jobs stay tasks.
- The channel's Integrations tab and Admin → Commands go into the lists
  of workflows (the channel's Workflows tab, the admins' overview); the
  web app's old pages, texts and mocks go.
- `docs/explanation/security.md` (integrations post as workflows),
  `deploy/OPERATIONS.md`, the handbook, texts in en/de/es and
  `CHANGELOG.md` ([Unreleased], Breaking) follow.
- `make lint test` passes; a reviewer's SHIP.
