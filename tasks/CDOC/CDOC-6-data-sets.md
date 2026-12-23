---
id: CDOC-6
title: Data sets and the live block for them
status: open
depends: [CDOC-4, CDOC-5]
---

`docs/explanation/data-sets.md`. Planned for 0.6.0.

Done when:

- The module `datasets` with its operations, limits, the three settings
  of who sees it, retention, holds, export and erasure.
- The workflow step `dataset` in the catalog and the builder, filled by
  `call` or a webhook; by `connector` once WF-18 has that step.
- The live block `data`: number with trend, table, line and bar chart;
  age and last failure; live by event. The dialog that connects a source
  says who will see the result.
- Setting `own`: nothing is called before the reader agreed.
- Each row keeps whose rights wrote it; widening keeps only those of the
  person who widens. Tests: an owner outside `chosen` who takes the filling
  workflow over and widens sees no earlier row, and a detached workflow's
  next run writes nothing.
- Tests that a reader outside `chosen` gets no name and no row in the
  browser, by the API, in search and through an assistant.
- Texts en/de/es; `make lint test` passes; a reviewer's SHIP.
