---
id: POLL-1
title: Polls in chat with open ballots, closing and the reminder
status: open
depends: []
---

ADR 0038, "Polls". A poll is a message with a form, in a part `polls` of
chat (not a module): posted in the message's transaction, its votes kept,
exported, erased and held as a form's answers are. This ticket brings
the part with both `votes` modes and open ballots; anonymous ballots
are POLL-2. Contract (`api/core.yaml`), generated code and chat's mocks
together.

Done when:

- `postMessage` takes `poll`: 2 to 20 options, single or multiple
  choice, optional `closesAt` and `remindAt`, `votes` `changeable`
  (default) or `final`, `ballot` `open`, and `recordsDecision` (default
  on, used by POLL-6); the question is the message's text. The stored form is derived from the poll, so a client that knows
  forms but not polls still votes.
- Voting is `answerInteraction`; a second answer is 409, and
  `replace: true` replaces the vote only on a `changeable` poll.
- `Message.interaction.poll` carries the options with their counts, the
  number of voters and the caller's own choice; results are live
  (clients refetch on the event).
- An open poll's vote emits `interaction.answered` to the conversation,
  reaches the sender (an assistant's thread, a webhook) and is audited.
  On a poll a legal hold covers, each replaced vote leaves the chat for
  the hold with its time (ADR 0023).
- The sender or a channel owner closes a poll; the api's poll round
  closes it at `closesAt` and writes `poll.closed` with the message's
  id. At `remindAt` it notifies, once, those who may vote and have not,
  by their notification settings, and not in a large conversation
  (ADR 0032). No vote is taken after closing.
- Chat's workspace settings hold the options per poll (default 20,
  ceiling 20) and who creates polls (default: whoever may post).
- The migration only expands; rolled back to 0.4 a poll is a form whose
  votes are kept.
- Unit tests: each mode, a replace on a `final` poll refused, closing by
  time and by hand, the reminder once, a hold with replaced votes.
