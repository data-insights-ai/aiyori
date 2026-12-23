---
id: CDOC-1
title: Documents people write together
status: open
depends: []
---

`docs/explanation/documents-and-polls.md` ("Documents", "Writing together") and ADR 0038. Planned for 0.6.0.

Done when:

- The module `documents` creates a document with its message, stores
  commits, moves and applies them behind a port, and answers
  `createDocument`, `getDocument` (JSON and Markdown), `listDocuments`,
  `sendDocumentCommit`, `listDocumentCommits` and `deleteDocument`, with
  its scopes, limits, policy, personal data and `document.changed`.
- The web feature: the card in the message, the page with the editor, the
  browser's part, unsent edits over a reload, who is there with their
  cursor, the list of a conversation's documents; texts en/de/es.
- The cross-test, the simulated sessions, damaged and hostile commits run
  in `make test`; the browser scenarios are an e2e spec.
- Comment ranges, exports, holds and retention may follow in CDOC-3 and
  CDOC-4, but nothing is released before them.
- `make lint test` passes; a reviewer's SHIP (migration, new
  dependency).
