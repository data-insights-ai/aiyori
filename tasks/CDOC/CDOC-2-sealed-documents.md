---
id: CDOC-2
title: Documents in end-to-end encrypted channels
status: open
depends: [CDOC-4, CDOC-5]
---

`docs/explanation/documents-and-polls.md` ("End-to-end encrypted
channels", "Documents, sealed"). Planned for 0.6.0.

Done when:

- A commit is sealed under an exporter secret of its own, signed by the
  leaf and bound to its document, version and ref; the server orders
  ciphertext and refuses one made on an older version.
- Devices hold each commit to the schema and the limits and drop one that
  breaks them as a whole.
- One snapshot per document and epoch, never replaced; objections, one per
  member, shown to who starts from it.
- Comments' ranges move on the device; versions are the snapshots. Live
  blocks that need the server's reading say they are not available.
- `make lint test` passes; a reviewer's SHIP.
