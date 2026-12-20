---
id: AGT-4
title: An agent is one thing in the web app and the API
status: open
depends: []
---

docs/explanation/agents.md, "One thing: the agent". Assistants and service accounts
become agents with a runtime, `hosted` (in Aiyori) or `external`
(outside), chosen when the agent is made. The one API break of 0.5.0,
marked `BREAKING CHANGE` with what a client calls instead.

Done when:

- `/agents` is the one collection: `createAgent` takes the owner and
  `runtime: hosted | external` (a hosted agent's settings with it);
  `getAgent`, `updateAgent`, `disableAgent`, `enableAgent` and
  `getAgentCapabilities` (a hosted agent's instructions, skills and
  connectors; an external one's grant and what it may post) serve
  every agent.
- Hosted only, `409 wrongRuntime` otherwise: `versions`,
  `evaluation-sets`, `evaluations`, `notes`. External only:
  `api-keys` (with `owner-access`), `webhook` (with `secret`,
  `deliveries`), `envelope`. `/assistants`, `/service-accounts` and
  `/me/service-accounts` are gone; operations and MCP tools take the
  agent's name.
- A user's `kind` is `person`, `agent`, `workflow` or `system` (a
  provisioning connection's or meeting feed's account, never listed or
  asked); `runtime` has no
  `none`; `askable` says whether an external agent can be asked where
  it is no member (webhook and envelope opt-in). The database keeps
  `assistant` and `service`; the API maps them.
- A workflow's account and an integration's are no agents: not in
  `listAgents`, the mention picker or the agents pages.
- Web app: "Agent" everywhere (en/de/es), one **New agent** whose form
  first asks where it runs, one dialog whose sections follow the
  runtime. An external agent's badge reads "Agent · outside" with its
  webhook's host; a hosted one's "Agent".
- `docs/explanation/security.md` (no runtime `none`), the handbook,
  `docs/explanation/assistants.md`, `CHANGELOG.md`
  ([Unreleased], Breaking) and the mocks follow.
- `make lint test` passes; a reviewer's SHIP (security-relevant).
