---
id: WF-3
title: The assistant step's writing tools under its owner's unattended trust rules
status: in-progress
depends: []
---

ADR 0037, "Autonomy": assistant steps keep ADR 0031. Nobody waits on
the run, so a writing tool beyond the conversation's own writes runs
only under a trust rule marked "also unattended", the owner's or the
organization's, and is refused otherwise. PR #49
(`feat/workflow-autonomy`) does this; it is open.

Done when:

- PR #49 is reviewed (`review-change`: SHIP) and merged.
- A workflow's assistant step is offered a writing tool only where the
  owner's or the organization's rule marked "also unattended" names it
  and the organization's trust policy allows unattended rules, and the
  call runs only when such a rule lifted it; the owner's own-account
  tools act as the owner.
- The step gets no tool that acts later (reminder, follow-up, task) and
  proposes no skill; event rules and observers get no writing tool.
- `dev/unfinished.txt` no longer lists the assistant step's writing
  tools and trust rules.
