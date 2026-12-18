---
id: POLL-3
title: A poll in the web app - voting, results and closing
status: open
depends: [POLL-1, POLL-2]
---

ADR 0038, "Polls", "Accessibility and phone". The web app shows a poll
message in all four modes. Design-system components, texts in English, German and Spanish,
WCAG 2.2 AA, chat's mocks.

Done when:

- Options are a radio or checkbox group in a `fieldset` named by the
  question; a `changeable` vote is changed, a `final` one says it is
  final.
- An open-ballot poll shows each result as text ("3 of 7 votes, 43 %")
  beside its bar and who chose what; a count that changes is announced
  politely.
- An anonymous poll shows no count and no number of voters while it is
  open: the caller sees only whether they voted (`voted`), and while
  `linkable` is true a notice that until closing someone with the
  database and the server's key could link voter and choice. Closed, it
  shows how many voted and, where `countsShown` (three voters or more),
  the results as text beside their bars; with fewer, only how many
  voted and that the counts stay hidden.
- The sender and a channel owner close the poll; `closesAt` and the
  closed state are shown.
- Results refetch on the poll's events; the browser does not poll.
- It stacks at phone width; component tests for each mode, the
  anonymous poll open, closed with fewer than three voters and closed
  with three, and the announcement.
