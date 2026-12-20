---
id: WF-12
title: The workflow builder, with a graph beside the list and parallel steps
status: open
depends: [WF-11]
---

docs/explanation/workflows.md, "Authoring". Workflows are built on a page of their own,
never in the channel's side panel.

Done when:

- A route per workflow opens the builder from the channel's Workflows
  tab, Settings → Workflows and the admins' overview.
- Desktop: the design system's flow editor (an issue and release there,
  on `NetworkGraph`) beside the list; steps dragged from a palette onto
  drop points and branches, moved by dragging; the selected step's form
  in a side panel; problems marked on the step. Phone: the list alone.
- Every drag has a button: "Add step" at each drop point, "Move up",
  "Move down", "Move to branch"; the graph works with arrow keys
  (WCAG 2.2, 2.5.7).
- A draft until "Save version"; the run view is the same graph and list
  with each step's state and the branch taken.
- Step `parallel` (up to 5 branches; join on all, any or n; the join
  cancels open branches and closes their forms) in the engine and the
  catalog.
- Texts en/de/es; `make lint test` and the builder's e2e spec pass.
