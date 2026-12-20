---
id: WF-15
title: The recordChanged trigger hears documents
status: open
depends: [ADR 0038 documents]
---

ADR 0037, "Triggers" (`recordChanged`): "or a document of the place got
an update". The record's part ships (memory's `channel-entries.changed`,
the overdue round); no `documents` module exists yet to emit
`document.changed`.

Done when:

- `documents` emits `document.changed` as an event modules hear;
  `workflows` hears it and imports nothing back.
- Trigger `recordChanged` gets a change `documentUpdated`: a document of
  the place got an update, once per document version.
- The catalog, the editor (en/de/es), the mocks and the handbook
  follow; `make lint test` passes.
