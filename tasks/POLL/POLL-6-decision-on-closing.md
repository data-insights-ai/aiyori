---
id: POLL-6
title: A closed poll records its decision
status: open
depends: [POLL-1, WF-4]
---

ADR 0038, "Outcome": with `recordsDecision` (default on) `memory` hears
`poll.closed` and adds a decision with `by` "poll". It works with
assistants and workflows switched off.

Done when:

- Closing a poll with `recordsDecision` adds a decision to the channel's
  record: the question, the option with the most votes and the counts,
  linked to the poll, with `by` "poll".
- A tie or no vote adds nothing; `recordsDecision: false` adds nothing.
- In a channel set to `propose` the decision is a proposal; in `act` it
  is in effect (WF-4), except as below.
- In an `act` channel the decision is a proposal when the poll's sender
  is no person (an assistant's `create_poll`, an integration) and the
  question carries any URL or mention: every one in such a question
  counts as foreign, with no run's material compared. The proposal
  names the poll's sender as where it came from.
- A poll closed twice (round and person at once) adds one decision.
- Unit tests for each case, with the assistant and workflows modules
  switched off, among them, in an `act` channel:
  - an integration's poll whose question carries a URL records a
    proposal, even when a member wrote the same URL in the channel;
  - an assistant's `create_poll` whose question carries a mention
    records a proposal;
  - a person's poll with the same URL records a decision in effect;
  - an integration's poll without URL or mention records one in effect.
