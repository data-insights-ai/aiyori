---
id: CDOC-4
title: Documents in search, retention, holds and exports
status: open
depends: [CDOC-3]
---

`docs/explanation/documents-and-polls.md` ("Documents": search, retention, deleting, legal holds, personal
data). Planned for 0.6.0.

Done when:

- `deleteDocument` takes the thread with it and is refused while a hold
  covers the document.
- Chat's search port for texts outside messages, filled by `documents`
  and `memory`; a hit opens the block.
- Retention of commits, versions and whole documents with their message
  and thread, also when a demo visitor's messages go; a device away longer than commits are kept brings its text
  as a new document.
- `module.Held`, the hold's export, a person's export and erasure.
- `make lint test` passes; a reviewer's SHIP.
