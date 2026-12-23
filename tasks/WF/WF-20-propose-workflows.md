---
id: WF-20
title: Agents propose workflows
status: open
depends: [CDOC-6, CDOC-7, WF-18]
---

`docs/explanation/workflows.md` ("API and MCP") and
`docs/explanation/data-sets.md` ("Agents build dashboards"). Planned for
0.6.0.

Done when:

- Hosted agents get the tool `propose_workflow`: it stores a disabled
  workflow the asker reviews in the builder and enables; nothing it
  names runs or is called before.
- Asked for a dashboard, an agent creates the document with its live
  blocks, the data set and the proposed workflow.
- `make lint test` passes; a reviewer's SHIP.
