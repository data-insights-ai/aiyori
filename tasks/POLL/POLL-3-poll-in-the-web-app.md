---
id: POLL-3
title: A poll in the web app - voting, results and closing
status: open
depends: [POLL-1]
---

ADR 0038, "Polls", "Accessibility and phone". The web app shows a poll
message in all four modes; anonymous mode is shown once POLL-2 is
merged. Design-system components, texts in English, German and Spanish,
WCAG 2.2 AA, chat's mocks.

Done when:

- Options are a radio or checkbox group in a `fieldset` named by the
  question; a `changeable` vote is changed, a `final` one says it is
  final.
- Each result is text ("3 of 7 votes, 43 %") beside its bar; a count
  that changes is announced politely; an open poll shows who chose
  what, an anonymous one only counts and its notice.
- The sender and a channel owner close the poll; `closesAt` and the
  closed state are shown.
- Results refetch on the poll's events; the browser does not poll.
- It stacks at phone width; component tests for each mode and the
  announcement.
