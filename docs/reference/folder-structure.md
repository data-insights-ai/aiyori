# Folder structure

Where each domain lives, and the shared pieces to reuse.

## Go

| Path | Holds |
|---|---|
| `api/` | the API contract (ADR 0003): `core.yaml`, a fragment per module, the bundled `openapi.yaml`; `surface/`, the generated snapshots of the MCP tools and the A2A card (ADR 0033) |
| `cmd/aiyori/` | the entry point; calls `internal/app` |
| `internal/app/` | the composition root: roles, configuration, wiring, error responses |
| `internal/app/cores/` | builds the cores for every role |
| `internal/app/limits/` | body sizes, contract limits, rate limits, deadlines, transfer rates |
| `internal/app/auditing/` | the audit log's configuration, keys and the verify, cut and prune roles |
| `internal/app/clienterrors/` | failures the web app reports from a signed-in browser |
| `internal/app/idempotency/` | `Idempotency-Key` retries of every POST that takes one (ADR 0033) |
| `internal/app/switches/` | the kill switches of the modules and their parts: state, gates, operations |
| `internal/app/settings/` | configuration from the environment |
| `internal/app/keyring/` | the 32-byte keys of the secret settings and their older keys |
| `internal/app/rekey/` | re-wraps sealed columns after a key-encryption key rotation |
| `internal/app/features/` | the module list, the only importer of a module's `wire`; `featurestest/` on fakes |
| `internal/app/migrations/` | the migration sets and each database login's rights (`rights*.txt`) |
| `internal/app/testdb/` | a migrated database per integration test |
| `internal/module/` | the core's slots for modules (ADR 0018), listing and background helpers; `moduletest/` fakes; `blobparts/`; `htmltext/`; `internal/module/cmd/modgen` writes the generated module parts |
| `internal/api/` | code generated from the contract |
| `internal/paging/` | page size, id cursor, refused cursor |
| `internal/maybe/` | `Value` of an optional field or a NULL column |
| `internal/gittest/` | git in a test's own repository |
| `internal/outbox/` | the one outbox writer and the relay's order; `outboxtest/` in memory |
| `internal/onetrip/` | the many writes of one change, sent to the database together |
| `internal/egress/` | every outside HTTP call except to model providers, and signed deliveries |
| `internal/pki/` | the internal certificate authority (ADR 0004) |
| `internal/apidocs/` | the website's API reference, generated from the contract |
| `internal/checks/` | repository rules as tests; `internal/checks/cmd/vulns` applies the scan exceptions (`make vulns`) |
| `internal/realtimeclient/` | a realtime client for integration and load tests |
| `internal/loadtest/` | the load test (`make load`); `internal/loadtest/cmd/aiyori-load` runs it |
| `internal/changelog/` | Conventional Commits: parser, `make lint-commits`, commit-msg hook, `make changelog` |
| `tools/` | pinned development tools; golangci-lint in `tools/lint/` |

## Cores and modules

| Path | Holds |
|---|---|
| `internal/<core>/` | a core (ADR 0001); its `README.md` names its parts |
| `internal/<core>/<part>/` | a domain of a core on the root's `Kernel`, with its own `Store` port; never imports an adapter |
| `internal/<core>/httpapi/`, `postgres/`, `<core>test/` | handlers, store with queries and migrations, fakes |
| `internal/<core>/<adapter>/` | further adapters, named after what they use (`identity/redis`) |
| `internal/modules/<name>/` | a feature module (ADR 0018): service facade, ports, errors, events; `<name>test/` fakes; `wire/` its `Module` |
| `internal/modules/<name>/internal/<part>/` | a domain of the module; never imports an adapter |
| `internal/modules/<name>/internal/<adapter>/` | the module's adapters (`postgres`, `httpapi`, `jobs`, clients) |

Every core and module has a `README.md` with its parts. Cores: `audit`,
`chat`, `compliance`, `identity`, `notify`, `realtime`. Modules under
`internal/modules/`: `agents` (A2A, AG-UI), `assistant`, `connectors`
([Connectors](../explanation/connectors.md)), `delivery` (web push, email digest), `datasets` (tables workflows fill, [Live data](../explanation/data-sets.md)), `demo`, `dictation`,
`documents` (written together, ADR 0038), `drafts`, `emoji`, `encryption` (MLS, ADR 0006), `gifs`, `groups`,
`google` (a person's calendars, Drive, documents, mail), `holds`,
`imports`, `integrations`, `invocations` (the log and grants of agent calls, ADR 0040), `mcp` (MCP endpoint, `llms.txt`), `meetings`,
`memory`, `previews`, `reminders`, `scanning` (malware scanning of uploads over ICAP), `scheduledmessages`, `scim`
([Provisioning over SCIM](../explanation/provisioning.md)), `shares`, `templates` (assistant templates, [Templates](../explanation/templates.md)),
`workflows` (ADR 0037).

## Web, deployment, documentation

| Path | Holds |
|---|---|
| `web/` | the React web app ([frontend](../explanation/frontend.md)) |
| `web/src/worker/`, `web/vite/appShell.ts` | the service worker and the Vite plugin that builds it |
| `web/public/` | icons and the generated `llms.txt` |
| `deploy/Dockerfile` | the `aiyori` image |
| `deploy/web/` | the `aiyori-web` image: app and documentation behind Caddy |
| `deploy/postgres/` | the `aiyori-postgres` image with pgvector |
| `deploy/compose/` | the Compose stack, overlays, backup and restore, hardening tests |
| `deploy/kubernetes/` | the Kustomize deployment (ADR 0021) |
| `deploy/OPERATIONS.md` | running a Compose host or a Kubernetes cluster |
| `dev/` | integration test services and the scripts behind `make check`, `make release-*`, `make secrets` |
| `.github/workflows/` | CI, the release on a version tag, OpenSSF Scorecard, the public website on GitHub Pages |
| `docs/` | the documentation website ([docs/README.md](../README.md)); `handbook.go` embeds it for the assistants |
| `docs/.vitepress/` | site configuration, navigation, link and CSP checks, axe |
| `homepage/` | the project's homepage on GitHub Pages, static HTML on the design system's stylesheets; `make pages` builds it with the handbook under it, `make pages-check` checks it in a browser |
| `tasks/` | open work, one file per ticket |
| `.claude/skills/` | workflows for AI agents |

## Shared pieces

Each exists once; extend it instead of adding a second (AGENTS.md,
"Reuse before you write").

| Piece | Where |
|---|---|
| Outside HTTP calls except to model providers | `internal/egress`: one `Client` per role, a client per use |
| Signed requests out (webhooks, commands, shares) | `internal/egress`: `Signed`, `Verify`, `Accepted`, `Outcome`, `Send`; `egresstest.Sender` |
| Transactions | rho-kit `infra/sqldb/pgx` `Pool.InTx`, `Pool.Querier(ctx)`, `AfterEnd`, `BeforeCommit` |
| Secrets at rest | rho-kit `crypto/envelope`, a Box per purpose (`internal/app/settings/kek.go`), a module's `Sealer` port; listed in `Schema.Sealed` |
| Stored token hashes | rho-kit `security/apikey.Hash` |
| Mentions in Markdown, and escaping them | `internal/chat/mentions`: `IDs`, `Replace`, `Escape`, `Literal` |
| Reading a message's Markdown as the web app renders it (GFM with footnotes) | `internal/chat/markdown`: `Parse` |
| Foreign input in what automation writes (URLs and mentions no person who may post wrote) | `internal/chat/foreign`: `Find`, `Judge` |
| The proposals a person decides in the conversations they post in | `internal/chat/deciding`: `Waiting` |
| The workspace's enabled admins | `identity.Service.AdminIDs` |
| Rate limits and concurrent slots | rho-kit `app/ratelimit` `KeyedLimiter` (registered in `internal/app/limits`, a module's via `Module.Limits` and `Core.LimiterOf`); rho-kit `runtime/concurrency` `KeyedSlots` |
| Sign-in at an outside service, token refresh | rho-kit `auth/oauth2` `Connector` |
| A realtime event or notification in the change's transaction | `internal/outbox` `Writer.Write`; `Core.Events` in a module |
| Many writes in one transaction that others wait for | `internal/onetrip`: `Do`; `Writer.Write` takes many entries |
| A worker that drains a leased queue | rho-kit `runtime/batchworker` `New` around `DrainLeased` |
| A background round | `module.Every` via `Core.Background`; `module.Round` |
| A large file read at any offset | rho-kit `infra/storage` `OpenReaderAt` |
| A file written in parts or streamed | `internal/module/blobparts` |
| The text of an HTML page or mail | `internal/module/htmltext`: `Text` |
| A needed module's service | `module.Need` (`Module.Needs`, `Core.Needed`) |
| What a module that needs another gives it | a `Provides` slot (and `Work` slot in the work role) bound late on `module.Core` in `internal/app/moduleslots.go` (`RunCosts`, `Agents`, `Webhooks`, `Skills`, `Builtins`) |
| A keyset-paged list | `module.ListingOf`, `KeyPageOf`, `AnswerPage` |
| Cases a fake and the PostgreSQL store both pass | `<name>test.StoreContract` (`internal/chat/chattest/contract`, `internal/modules/assistant/assistanttest/contract`) |
| Page size, cursor, refused cursor | `internal/paging` |
| An optional field or NULL column | `internal/maybe`: `Value` |
| Git in a test | `internal/gittest`: `Run`, `Command`, `Isolate` |
| A realtime client | `internal/realtimeclient`: `Dial`, `Conn.Call`, `Options.Hear` |
