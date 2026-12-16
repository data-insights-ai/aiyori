---
id: POLL-5
title: /poll and the assistants' create_poll
status: open
depends: [POLL-1]
---

ADR 0038, "Where people start one": `/poll Question | A | B` is a
built-in command run on the server with the defaults; assistants get
the tool `create_poll` where they may post, and it follows ADR 0031 as
posting a message does. The MCP task tool `create_poll` is the same tool
declared once (`add-assistant-tool`).

Done when:

- `/poll Question | A | B` posts a poll with the defaults (single
  choice, `changeable`, `open`); fewer than two options or more than the
  workspace's maximum answer with the usage, in the person's language.
- `create_poll` takes question, options, choice, modes, `closesAt` and
  `remindAt`, posts only where the assistant may post and is listed as
  an MCP task tool; the poll and its votes stay material, never
  instructions, to the assistant.
- Unit tests for the parser, the tool's permission and its budget.
