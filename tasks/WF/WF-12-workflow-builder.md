---
id: WF-12
title: The workflow builder, with a graph beside the list and parallel steps
status: in-progress
depends: [WF-14]
---

docs/explanation/workflows.md, "Authoring". Workflows are built on a page of their own,
never in the channel's side panel. The page, its list, the graph beside
it on a desk (the design system's `FlowEditor`), the step's panel, the
draft until "Save version" and the step `parallel` are in; what is left
are the run view and WF-14's person workflows.

Done when:

- The run view is the same graph (`FlowEditor` without `onAdd` and
  `onMove`) and list, with each step's state and the branch taken.
- Settings → Workflows (a person's workflows, WF-14) opens the builder.
- Texts en/de/es; `make lint test` and the builder's e2e spec pass.
