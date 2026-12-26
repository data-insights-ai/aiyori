---
id: POLL-9
title: Anonymous polls in end-to-end encrypted channels
status: blocked
depends: []
---

Built on the branch `feat/anonymous-sealed-polls` (a draft pull request):
ballots with blind-signed tokens (RFC 9474) over a request without
session, verified and counted on the devices. Blocked on an outside
review, which Markus commissions; its brief, with the open questions, is
`docs/reference/anonymous-ballots.md`. The branch is not merged before.

Done when:

- The review's findings are answered, and the brief says the outcome.
- `make lint test` passes on the branch brought up to date with `main`;
  a reviewer's SHIP; merged.
