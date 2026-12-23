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
  leaf, bound to its document, version, ref and schema number, and chained
  to what came before and to the document's state; the server orders
  ciphertext and refuses one made on an older version. Tests with a server
  that forks, reorders or replays: the device stops and says so.
- Devices hold each commit to the schema and the fixed limits and drop one
  that breaks them as a whole; one below a commit's schema number asks to
  reload.
- A snapshot at each epoch and at half the retention period, never
  replaced; objections, one per member and snapshot; the document is read
  only until a settling commit names the chosen text. Tests: a late
  objection, a split, a wrong hash and an epoch change meanwhile all end
  with one text on every device.
- Comments' ranges move on the device; versions are the snapshots. Live
  blocks that need the server's reading say they are not available.
- `make lint test` passes; a reviewer's SHIP.

To settle in the text while building:

- After a split the hash of the previous ciphertext differs too, so the
  exception for a settling commit, and for the snapshot asked for before
  it, names both hashes. A device that cannot find the named text among
  the snapshot and its objections stops and does not guess.
- A device that stopped at a split does not hold the newest version. It
  may object with the last text it accepted, or its half's text could not
  be chosen.
