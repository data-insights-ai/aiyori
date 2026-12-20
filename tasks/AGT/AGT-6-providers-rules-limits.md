---
id: AGT-6
title: AI providers, rules for agents per scope, and one limits page
status: open
depends: []
---

"AI keys" are the AI providers' accounts, not API keys. Rules, skills,
connectors and instructions each repeat the same scopes (workspace,
channel, person, agent) with an enum of their own. Limits live in four
places. API parts are in the 0.5.0 break.

Done when:

- `/ai-keys` becomes `/ai-providers` (operations, MCP tools, texts:
  "AI providers"); `BREAKING CHANGE`.
- One schema `AgentScope` (`organization`, `channel`, `person`, `agent`)
  replaces `AssistantHookScope`, `SkillScope` and the inline enums.
- Web app: one **Rules for agents** page per scope (Admin for the
  workspace, the channel's details, Settings for oneself, the agent's
  dialog) holding its instructions, rules (hooks), skills and
  connectors, linking to what it overrides above.
- Web app: one **Limits** page in Admin: runs per person, calls per
  asker and channel, workflow limits, and money per person on the AI
  providers, each with its current use.
- Texts en/de/es, handbook, mocks, `CHANGELOG.md`; `make lint test`
  passes; a reviewer's SHIP.
