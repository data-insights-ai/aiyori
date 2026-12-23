---
id: CDOC-1
title: The pages of the documents people write together
status: in-progress
depends: []
---

`docs/explanation/documents-and-polls.md` ("Documents", "Writing together") and ADR 0038. Planned for 0.6.0.
The server's part is the module `documents`; the browser's rule is in
`web/src/features/documents/` (`steps.ts`, `together/`).

Done when:

- The web feature: the card in the message, creating a document from the
  composer, the page with the editor, sending and hearing commits, unsent
  edits over a reload, who is there with their cursor, the list of a
  conversation's documents and the policy in the administration; texts
  en/de/es and a handbook page.
- The trial's browser scenarios are an e2e spec.
- Comment ranges, exports, holds and retention may follow in CDOC-3 and
  CDOC-4, but nothing is released before them.
- `make lint test` passes; a reviewer's SHIP.
