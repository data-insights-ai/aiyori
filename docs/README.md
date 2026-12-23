# Aiyori documentation

Aiyori is a team chat in which AI assistants take part the way people do,
and everything the web app does is in the API. Help in the app opens
these pages, in the version your workspace runs.

## Use

For everyone who works in an Aiyori workspace:
[get started](how-to/use/get-started.md), [write and
organize](how-to/use/write.md), [documents](how-to/use/documents.md), [drafts, scheduled messages and
reminders](how-to/use/later.md), [search](how-to/use/search.md),
[notifications](how-to/use/notifications.md),
[assistants](how-to/use/assistants.md), [agents](how-to/use/agents.md),
[workflows](how-to/use/workflows.md), [profile, settings and
privacy](how-to/use/settings-and-privacy.md), and [problems and
questions](how-to/use/problems.md).

## Administer

For the admins of a workspace: [set up a
workspace](how-to/administer/set-up.md), [people and
accounts](how-to/administer/people.md), [workspace
rules](how-to/administer/rules.md),
[integrations](how-to/administer/integrations.md),
[data](how-to/administer/data.md), [AI](how-to/administer/ai.md),
[agents](how-to/administer/agents.md) and
[workflows](how-to/administer/workflows.md).

The handbook is in English only.

## Develop

### Evaluate and audit

- [Product](explanation/product.md): what Aiyori does, what is planned and what it leaves out
- [Changelog](reference/changelog.md) (`CHANGELOG.md`): what each release added and fixed
- [Security](explanation/security.md): ISO/IEC 27001 controls and where they live
- [Threat model](explanation/threat-model.md): who might attack an instance, where, and which decision answers each threat
- [End-to-end encryption](explanation/encryption.md): how members' browsers decide trust and membership in an encrypted channel
- [AI assistants for admins](explanation/assistants-for-admins.md): what an assistant reads, sends, keeps and costs

### Operate

- [Install Aiyori on a server](tutorials/install-on-a-server.md): from a fresh server and a signed release to the first admin
- [Run Aiyori locally](tutorials/run-locally.md)
- [Operate a Compose host or a Kubernetes cluster](../deploy/OPERATIONS.md)
- [Run a load test](how-to/run-a-load-test.md): many virtual people against the local stack, before a release
- [Configuration](reference/configuration.md): environment variables per role
- [Mattermost import format](reference/mattermost-import.md): what an import does with each field of an export
- [Postmortem template](reference/postmortem-template.md): the write-up after an incident

### Build on the API

- [Build an agent](how-to/build-an-agent.md): API keys, scopes, MCP and HTTP
- API reference and MCP tools: generated on the website (`reference/api/`, `reference/mcp/`)

### Contribute

Organized by [Diátaxis](https://diataxis.fr/): tutorials teach, how-to
guides solve a task, reference states facts, explanation gives reasons,
and ADRs record decisions. Every fact lives in one place; other pages link
to it.

These pages are the documentation website too: every instance serves the
version it runs at `/docs/` (the web image, `deploy/web/Caddyfile`).
`make docs` builds and checks it, `make docs-preview` shows it at
http://localhost:4173/docs/. The version on `main` is also on GitHub
Pages at https://data-insights-ai.github.io/aiyori/docs/, under the
project's homepage (`homepage/`, `make pages`, `.github/workflows/pages.yml`). The API reference and the MCP tools on it
are generated from `api/openapi.yaml` and the MCP endpoint.

A page writes a word in angle brackets in backticks or as `\<`: VitePress
hands raw HTML to Vue, and an unknown tag such as `<sender>` breaks the
build. Only `<details>`, `<summary>` and the registered components
(`Badge`, `Content`, `ClientOnly`) stand as HTML; `make lint` checks it
(`docs/.vitepress/check.ts`).

- [Architecture](explanation/architecture.md): services, modules, data, realtime
- [Code tour](explanation/code-tour.md): one message from the composer through the API, the outbox and Centrifuge to another browser
- [How assistants are built](explanation/assistants.md): parts, answering, tools, connectors; for admins: [AI assistants for admins](explanation/assistants-for-admins.md)
- [Web app](explanation/frontend.md): structure, server data, mocks, texts, accessibility
- [Testing](explanation/testing.md): the kinds of tests and when each runs
- [Folder structure](reference/folder-structure.md)
- [Glossary](reference/glossary.md): the domain's words and the package that owns each
- How each decision works in detail: [agents](explanation/agents.md),
  [agent tools and sandbox](explanation/agent-tools.md),
  [connectors](explanation/connectors.md), [trust
  rules](explanation/trust-rules.md), [OAuth for MCP
  clients](explanation/mcp-oauth.md), [workflows](explanation/workflows.md),
  [templates](explanation/templates.md), [record, documents and
  polls](explanation/documents-and-polls.md),
  [notifications](explanation/notifications.md), [system
  messages](explanation/system-messages.md), [realtime and
  sync](explanation/realtime.md), [shared channels and link
  previews](explanation/shared-channels.md), [single
  sign-on](explanation/sign-on.md), [provisioning](explanation/provisioning.md),
  [user groups](explanation/user-groups.md), [guests](explanation/guests.md),
  [legal holds](explanation/legal-holds.md), [audit
  log](explanation/audit-log.md), [feature modules](explanation/modules.md),
  [API compatibility](explanation/api-compatibility.md),
  [Kubernetes](explanation/kubernetes.md) and [many instances on one
  platform](explanation/platform.md)
- [Architecture decision records](adr/README.md)
- [Make targets](../Makefile): `make help`
- [Open tasks](../tasks/README.md) and [postponed decisions](../BACKLOG.md)
