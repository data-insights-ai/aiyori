---
id: WF-2
title: A channel's owners set their own limits and retention within the policy's
status: open
depends: [WF-1]
---

ADR 0037, "Limits" and "Retention": every limit is a default that
admins change for the workspace and a channel's owners for their
channel, within the workspace's value; admins set a retention period
for run data and a channel's owners one within it. Today only the
workspace's policy exists. Every value is an API operation (AI first)
with contract, generated code and mocks; channel managers (owners and
admins) set them, members read them.

Done when:

- A channel's owners read and set their channel's workflow limits (each
  limit of the policy) and run-data retention through an operation
  `x-channels: true`; a value above the workspace's, or a retention
  longer than the workspace's for workflows, is refused and names the
  field. An update names the version it read (409 otherwise).
- The engine counts each channel's runs with that channel's values: the
  runs per hour and at once, the failed runs in a row before a pause,
  the workflows per channel. A workspace value lowered below a
  channel's value takes effect for that channel at once.
- The compliance sweep empties a run's data after the shortest of the
  channel's retention, the policy's period and the channel owners'
  period for workflows.
- The change is audited by identifiers, with who changed it and the
  key they used, and sends an event with ids to the channel's topic.
- The web app: the channel's settings have a **Workflow limits** section
  where owners see and set each limit and the run-data retention, with
  the workspace's value shown as the maximum, a value above it marked
  on its field, and a 409 shown as a conflict with a reload; members
  see the values read-only. Texts in English, German and Spanish, WCAG
  2.2 AA, at 320 px, the mocks updated; component tests for an owner
  and a member.
- Unit tests: a channel value within, at and above the workspace's; the
  sweep with each of the three periods the shortest.
- `dev/unfinished.txt` no longer names a channel's owners' own limits
  and retention.
