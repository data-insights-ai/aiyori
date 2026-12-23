---
id: CDOC-3
title: Versions and comments of a document
status: open
depends: [CDOC-1]
---

`docs/explanation/documents-and-polls.md` ("Documents": versions, comments). Planned for 0.6.0.

Done when:

- Versions when edits pause, every 200 commits and before automation
  writes; `listDocumentVersions`
  and `restoreDocumentVersion`; the page shows a version beside the
  current text.
- Comments as replies in the document's thread with a range the server
  moves; tests hold a range through typing, a new line before it, a
  heading, a list, a join and its deletion.
- Texts en/de/es; `make lint test` passes; a reviewer's SHIP.
