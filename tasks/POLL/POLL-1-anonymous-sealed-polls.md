---
id: POLL-1
title: Anonymous polls in end-to-end encrypted channels
status: blocked
depends: []
---

`docs/explanation/documents-and-polls.md` ("Polls, sealed": anonymous
ballots with blind signatures, RFC 9474). Blocked on an outside review
of the design, which Markus commissions.

Done when:

- The review's findings are answered.
- Ballots carry blind-signed tokens over a request without session; the
  server takes one per token; devices verify and tally.
- `make lint test` passes; a reviewer's SHIP.
