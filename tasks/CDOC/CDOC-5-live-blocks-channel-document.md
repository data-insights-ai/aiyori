---
id: CDOC-5
title: Live blocks and the channel document
status: open
depends: [CDOC-1]
---

`docs/explanation/documents-and-polls.md` ("Documents": live blocks; "The channel document"). Planned for
0.6.0.

Done when:

- The slot through which a module brings a live block, server side and in
  its web feature; `entries` from memory, `poll` and `query` from chat,
  `recent`. A block whose module is off says so.
- Every channel's document on first use, `setChannelDocument`, and a new
  member's first look at it; its text stays while its history expires.
- Texts en/de/es; `make lint test` passes; a reviewer's SHIP.
