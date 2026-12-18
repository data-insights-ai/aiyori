---
id: POLL-8
title: Sealed polls with open ballots in encrypted channels
status: open
depends: [POLL-1]
---

ADR 0038, "Polls, sealed", and ADR 0006, "Polls and documents". The
server cannot read an encrypted channel, so members' devices tally and
the server stores and bounds ciphertext. Anonymous sealed polls wait for
an outside review and are not part of this ticket.

Done when:

- In an encrypted channel the question and options are sealed in the
  poll's message; in clear the server gets only the poll's id, its modes
  and `closesAt`.
- A ballot is a sealed message that names the poll in clear. The server
  takes one per member (a later one replaces it where votes are
  `changeable`; a hold keeps the replaced ciphertexts) and none after
  `closesAt`.
- Members' devices tally and show the results as a plain channel's poll
  does (chat's `polls`, `PollMessage`); the server learns who voted and
  when, never what.
- The composer's "Poll…" (`pollAction`, today only among chat's plain
  composer actions) and its dialog create a sealed poll there; the
  anonymous mode is shown as coming, not as missing for good.
- Unit tests for the server's bounds; a browser test where two devices
  vote and both tally the same.
