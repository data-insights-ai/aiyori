---
id: WF-5
title: Channel labels
status: open
depends: []
---

ADR 0037, "A label as a place": labels are chat's. Admins manage the set
of labels ("customer", "project"); a channel's owners put them on their
channel. Workspace workflows (WF-6) and a template's `channel` part
(TPL-2) use them. Every function is an API operation; contract,
generated code, mocks, texts in English, German and Spanish, WCAG 2.2
AA.

Done when:

- Admins create, rename and delete labels; a channel's owners and
  admins put a label on a channel and take it off.
- A channel returns its labels; channels are listed by label.
- Each change is audited by identifiers and sends an event with ids to
  the channel's topic (for a label on a channel) or to everyone signed
  in (for the set); clients refetch.
- The web app: the admins' list of labels, and the labels in a
  channel's settings, at phone width.
- The migration only expands.
- Unit tests: who may put a label on and take it off; a deleted label
  is taken off every channel.
- `dev/unfinished.txt` names "workspace workflows" without "with
  labels".
