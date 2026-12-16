---
id: POLL-2
title: Anonymous polls
status: open
depends: [POLL-1]
---

ADR 0038, "Polls": `ballot: anonymous`. Nobody (the sender, admins, the
API, a person's export, a hold's export) sees who chose what; until
closing, someone with the database or a backup could link voter and
choice, and the poll says so.

Done when:

- An anonymous vote goes to no sender, assistant or webhook, emits no
  `interaction.answered`, only `poll.counted` with the message's id
  when the counts change.
- The poll stores that a person voted, without a time, and the choice
  apart from it. A `final` choice is only an increment of a per-option
  counter. A `changeable` choice is filed under a key derived from the
  person and a secret of the poll until closing; closing adds the
  choices to the counters and deletes them, their keys and the secret,
  under `chat.holds` shared and regardless of a hold.
- Counts show from three ballots on, then change only after at least two
  new ballots since the last change, and at closing.
- The audit writes one entry per voter at closing, that they voted,
  never the choice or when. A hold keeps the counts and who voted,
  without times.
- The poll shows that it is anonymous and what the database could link
  until closing.
- `deploy/OPERATIONS.md` says to close anonymous polls before rolling
  back to 0.4, which would store each vote with its voter.
- Unit tests: no row links voter and choice after closing; the count
  thresholds; nothing reaches a sender or webhook.
