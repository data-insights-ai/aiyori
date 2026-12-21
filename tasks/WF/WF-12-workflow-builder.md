---
id: WF-12
title: The workflow builder, with a graph beside the list and parallel steps
status: in-progress
depends: []
---

docs/explanation/workflows.md, "Authoring". Workflows are built on a page of their own,
never in the channel's side panel. The page, its list, the graph beside
it on a desk (the design system's `FlowEditor`), the step's panel, the
draft until "Save version" and the step `parallel` are in; what is left
is the run view.

Done when:

- The run view is the same graph (`FlowEditor` without `onAdd` and
  `onMove`) and list, with each step's state and the branch taken.
- Texts en/de/es; `make lint test` and the builder's e2e spec pass.
