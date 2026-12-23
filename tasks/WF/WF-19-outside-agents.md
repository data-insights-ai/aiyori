---
id: WF-19
title: A workflow asks an agent that runs outside
status: open
depends: [WF-18]
---

`docs/explanation/workflows.md` ("API and MCP") and
`docs/explanation/agents.md` ("One thing: the agent"). Planned for
0.7.0.

Done when:

- The `agent` step may ask an agent that runs outside. How long a run
  waits for an answer that may never come is a decision of its own,
  taken with Markus before this ticket starts.
- `make lint test` passes.
