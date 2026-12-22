---
id: CDOC-2
title: Documents in end-to-end encrypted channels
status: open
depends: [CDOC-1]
---

`docs/explanation/documents-and-polls.md` ("End-to-end encrypted
channels", "Documents, sealed"). Planned for 0.6.0.

Done when:

- Every Yjs update is sealed as an MLS application message; the server
  stores and bounds ciphertext and applies nothing.
- One snapshot per document and epoch, sealed anew by a member's device;
  other devices send what a snapshot lacks and say so.
- Live blocks that need the server's reading say they are not available.
- `make lint test` passes; a reviewer's SHIP.
