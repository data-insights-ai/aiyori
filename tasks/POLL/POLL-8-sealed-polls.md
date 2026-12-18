---
id: POLL-8
title: Sealed polls with open ballots in encrypted channels - the devices' part
status: open
depends: []
---

ADR 0038, "Polls, sealed", and ADR 0006, "Polls and documents". The
server takes sealed polls: `postMessage` with `ciphertext` and
`sealedPoll` (modes and `closesAt` only; anonymous is 422),
`Message.sealedPoll`, `castSealedBallot` and `listSealedBallots` (one
ballot per member as ciphertext, replaced only where `changeable`, none
once closed, `interaction.answered` per ballot) and `closeSealedPoll`
(`poll.closed`); chat's mocks answer all of them. What is left is the
devices' part in the web app (encryption feature and chat's `polls`).
The server checks only the epoch a ballot claims, so a member could
replay another's ciphertext as theirs: the devices hold each ballot to
its sender. Anonymous sealed polls wait for an outside review and are
not part of this ticket.

Done when:

- The composer's "Poll…" (`pollAction`, today only among chat's plain
  composer actions) and its dialog (`PollDialog`) in an encrypted
  channel seal the question, options and `multiple` in the poll's
  message and post it with `sealedPoll`; the anonymous mode is shown as
  coming, not as missing for good.
- A vote is sealed on the device as a ballot naming the poll's id and
  the choice (`castSealedBallot`, `replace` where changeable).
- Members' devices open the ballots (`listSealedBallots`, refetched on
  `interaction.answered`) and drop a ballot whose MLS sender credential
  is not its row's `userId`, whose poll id inside is not this message,
  that repeats a ciphertext, or that is no valid choice; then tally and
  show the results as a plain channel's poll does (`PollMessage`).
- A member who joined after some ballots were cast sees how many
  ballots this device cannot open, counted apart, never guessed.
- Browsers turn `canVote` off at `closesAt` by their own clock (the
  server sends no event then); the sender and a channel owner close the
  poll before (`closeSealedPoll`).
- A browser test where two devices vote and both tally the same.
