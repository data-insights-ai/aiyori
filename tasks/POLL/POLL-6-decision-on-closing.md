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
  question carries a URL or a mention no person who may post in the
  channel wrote, compared as WF-4 compares; it names where the URL or
  mention came from.
- A poll closed twice (round and person at once) adds one decision.
- Unit tests for each case, with the assistant and workflows modules
  switched off, among them: in an `act` channel, a poll an integration
  posted whose question carries a URL from its own payload records a
  proposal, a person's poll with the same URL records a decision in
  effect, and an integration's poll without URL or mention records one
  in effect.
