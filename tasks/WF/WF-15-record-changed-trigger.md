---
id: WF-15
title: The recordChanged trigger hears documents
status: open
depends: [CDOC-3]
---

docs/explanation/workflows.md, "Triggers" (`recordChanged`): "or a document of the place got
an update". The record's part ships (memory's `channel-entries.changed`,
the overdue round); no `documents` module exists yet to emit
it.

Done when:

- `documents` emits `document.saved` as an event modules hear;
  `workflows` hears it and imports nothing back.
- Trigger `recordChanged` gets a change `documentUpdated`: a document of
  the place got an update, once per saved version; the event carries the
  run depth, and a workflow does not hear a version that only it changed.
- The catalog, the editor (en/de/es), the mocks and the handbook
  follow; `make lint test` passes.
