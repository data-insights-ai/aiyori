---
id: CDOC-3
title: Versions and comments of a document
status: open
depends: []
---

`docs/explanation/documents-and-polls.md` ("Documents": versions, comments). Planned for 0.6.0.

Done when:

- Versions when edits pause and every 200 commits, none equal to the
  last; `listDocumentVersions`
  and `restoreDocumentVersion`; the page shows a version beside the
  current text.
- A mention written into a document notifies the person once the edits
  pause, as one in a message does; the handbook (`docs/how-to/use/documents.md`)
  says so instead of the opposite.
- Comments as replies in the document's thread with a range the server
  moves; tests hold a range through typing, a new line before it, a
  heading, a list, a join and its deletion.
- Texts en/de/es; `make lint test` passes; a reviewer's SHIP.
