---
id: CDOC-1
title: Documents and the channel document
status: open
depends: []
---

`docs/explanation/documents-and-polls.md` and docs/explanation/documents-and-polls.md. Planned for
0.6.0.

Done when:

- A spike picks the Yjs engine ("Collaboration engine"): both pure-Go
  ports run our cross-test against the web app's `yjs` and
  `@tiptap/y-tiptap` and our fuzz targets, with caps inside apply.
- The module `documents`: updates and versions, comments, live blocks
  (`entries`, `poll`, `query`, `recent`), the channel document,
  autonomy in documents (suggestions, foreign input, undo of one
  change), search, retention, `module.Held`, export and erasure.
- The tools `create_document` and `edit_document`; the operations and
  scopes of "API, compatibility and rollback"; texts en/de/es.
- `make lint test` passes; a reviewer's SHIP (migration, new
  dependency).
