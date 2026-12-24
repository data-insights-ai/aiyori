---
id: CDOC-6
title: Data sets from connectors
status: open
depends: [CDOC-4, CDOC-5]
---

`docs/explanation/data-sets.md`. Planned for 0.6.0.

Done when:

- The workflow step `dataset` is filled by the step `connector` once
  WF-18 has it, with a test that rows read with an owner's connection keep
  that owner.
- Setting `own` takes the reading tools of connected MCP servers that the
  admins released, not the built-in connectors' alone.
- Texts en/de/es; `make lint test` passes; a reviewer's SHIP.
