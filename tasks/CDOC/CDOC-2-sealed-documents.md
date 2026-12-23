---
id: CDOC-2
title: Documents in end-to-end encrypted channels
status: open
depends: [CDOC-4]
---

`docs/explanation/documents-and-polls.md` ("End-to-end encrypted
channels", "Documents, sealed"). Planned for 0.6.0.

Done when:

- Every commit is sealed as an MLS application message; the server
  orders and bounds ciphertext, applies nothing and refuses one made on
  an older version, which the device moves itself.
- One snapshot per document and epoch, sealed anew by a member's device;
  other devices compare it with their own state and say so where they
  differ.
- Live blocks that need the server's reading say they are not available.
- `make lint test` passes; a reviewer's SHIP.
