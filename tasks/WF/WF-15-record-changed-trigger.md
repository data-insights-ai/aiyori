---
id: WF-15
title: The recordChanged trigger
status: open
depends: [WF-11]
---

ADR 0037, "Triggers" (`recordChanged`). Event rules of kind `question`
and `actionItem` become `recordChanged` → `remind` (WF-16), so the
trigger comes first.

Done when:

- `memory` emits `channel-entries.changed` and `documents` emits
  `document.changed` as events modules hear (ADR 0038); `workflows`
  hears them and imports neither back.
- Trigger `recordChanged`: an entry of the record was written, changed,
  confirmed or done, or is overdue by N minutes; or a document of the
  place got an update. The overdue case fires from the module's round,
  once per entry and due time.
- The catalog, the editor (en/de/es), the mocks and the handbook
  follow; `make lint test` passes.
