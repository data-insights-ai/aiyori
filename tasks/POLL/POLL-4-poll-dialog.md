---
id: POLL-4
title: The dialog that creates a poll
status: open
depends: [POLL-2, POLL-3]
---

ADR 0038, "Where people start one": the composer's "+" opens a dialog,
chat's feature, folder `polls`. Design-system components, texts in
English, German and Spanish, WCAG 2.2 AA.

Done when:

- "+" in the composer offers "Poll" where the person may create polls
  (chat's workspace settings) and opens the dialog.
- The dialog takes the question, 2 to the workspace's maximum of
  options (add, remove, reorder with buttons), single or multiple
  choice, `votes` and `ballot` mode, `closesAt`, `remindAt`, and whether
  closing records a decision (`recordsDecision`, default on); it posts
  with `postMessage`.
- Invalid input is marked on its field; it works with the keyboard and
  at phone width.
- Component tests for the limits and each mode.
