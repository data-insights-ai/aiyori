---
id: WF-11
title: Steps and triggers say what they do
status: in-progress
depends: []
---

ADR 0037, "Triggers" and "Steps" (0.5.0). The step kinds are named
after what they do, before 0.5.0 ships their names in the API. The
rest of "Integrations, event rules and recurring tasks become
workflows" is split into WF-13 to WF-17.

Done when:

- Step kinds renamed: `assistant` → `agent`, `entry` → `record`; the
  agent step names its agent in `agentId`, a field of type `agent`
  whose picker lists the agents that run in Aiyori. A host that ran a
  0.5.0 release candidate keeps its workflows: a migration renames the
  kinds and the field in stored versions, steps of runs and the
  policy's allowed kinds.
- Labels say what a step does ("Ask an agent", "Post a message", "Ask
  people and wait", "Start a poll", "If … otherwise", "Add to the
  record", "Remind someone"; "On a schedule", "When a message is
  posted", "When someone joins", "When started with a command"), each
  with a line in the step picker, in en/de/es.
- The catalog's web mock, the daily standup template, the handbook and
  the module's README follow; `make lint test` passes.
