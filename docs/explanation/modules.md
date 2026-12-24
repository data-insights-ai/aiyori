# Feature modules

The decision is [ADR 0018](../adr/0018-feature-modules.md); this page holds how it works and why.

Wired centrally, a feature such as the Mattermost import edits dozens of
central files, a test stack that misses a new field crashes on a nil
pointer, and a reviewer cannot see the feature as one piece. Ports and
adapters and the core's dependency direction are in ADR 0001.

## Core and modules

A **module** is a feature compiled into the binary that registers into
fixed slots of a small core. It is its folders, its contract fragment
`api/modules/<name>.yaml` and one line in the module list
(`internal/app/features/features.go`); removing the three takes it out
of the build. `api.Assemble` refuses a fragment whose module is not
listed.

Code earns a module when it owns a schema, can be switched off, or
could be owned by someone else; a module groups its sub-domains (the
assistant's billing, skills, rules, hooks, feedback, sandbox). The core
(`internal/<name>`) is never switched off: identity (access changes in
one transaction), chat (attachments change in the message's
transaction), realtime, audit, notify (every module uses them),
compliance (it asks every module through its slot), `internal/app` and
`internal/module`. Chat's parts for modules (`answers`, `wake`,
`observing`, `relayed`, `importing`, `grouplinks`) write chat's rows in
chat's transaction. A package becomes a module only once nothing but
`internal/app` imports it.

A module has one schema and one public root package (service facade,
ports, errors, events); others import only that root and its fakes
(`<name>test`). Sub-packages under `internal/modules/<name>/internal/`
hold one domain each, at most 20 source files (an adapter or fakes 25).
Only the module list imports `wire/module.go`, the module's composition
root.

## The slots

The slots are small Go types in `internal/module`, only for fan-out,
where the core asks every module the same question. Calls between
modules stay explicit ports and outbox events; a module never hooks into
another's pipeline.

A module returns an explicit struct (`module.Module`, `Provides`), so
the compiler checks every signature. `module.BuildAll` refuses a module
that declares no personal data or `None` with functions, is listed
twice, has a queue without workers, hears an event nobody emits, or
needs an unlisted module; a needed module is built first.

- **Schema.** Own migrations and its part of each login's rights,
  applied after the core's. A module's table may reference the core's,
  never the reverse.
- **Configuration** goes through `module.Env`, which reports every bad
  setting at once. A setting is named after what it configures (`SMTP_*`,
  `AI_*`), the module's name only for the module itself
  (`REMINDERS_INTERVAL`).
- **Route limits** (`x-body-limit`, `x-stream`, `x-latency-excluded`)
  and endpoints outside the contract (`x-endpoints` with `x-access`) are
  contract extensions (ADR 0003); `make generate` writes the limits into
  the Caddyfile and alert rules.
- **Rate limits** are declared in `Module.Limits` and asked for by name
  (`Core.LimiterOf`).
- **Events.** A module hears the core's and other modules' events as
  River jobs on its own queue, at least once, so handlers are
  idempotent. An event for no browser goes on `identity.ServerTopic`;
  one for every admin is written once on `identity.AdminsTopic`, and the
  relay tells each admin after the commit.
- **Personal data** (ADR 0016): `None` with the reason, or `Export` and
  `Erase`. Parts that act in a person's name erase before chat, parts
  that only record the person after it. Export fields are declared in
  the fragment (`x-personal-data`) and tested against it.
- **Assistant tools** come through `Provides.AssistantTools` and
  `Module.MCPTools` ([Connectors](../explanation/connectors.md), `docs/explanation/assistants.md`).
- **Search.** What a module keeps of conversations outside their messages
  comes through `Provides.Texts` and, as assistants search in the work
  role, `Work.Texts` ([Record, documents and polls](../explanation/documents-and-polls.md)).
  Chat's search decides who reads a hit.
- **Live blocks** come through `Provides.LiveBlocks`: the kinds of block
  that show a module's data in a document, by an operation and its
  parameters ([Record, documents and polls](../explanation/documents-and-polls.md)).

Other shared parts (round metrics, web realtime events, demo seed, alert
rules) get a slot only when a first module needs one.

A core package that calls a feature (link previews, push) defines the
port in its own package, as narrow as that use; the module returns it in
`Provides.Ports`. `internal/app` wires all core ports through one table
and refuses two modules setting the same port. An optional port
defaults to a no-op; each core service checks its ports at start.

## Transactions between modules

A module calls another's root service or a core port and never touches
another's schema, not even in one transaction. A service joins its
caller's transaction through the context: stores query on
`pool.Querier(ctx)` of rho-kit's `infra/sqldb/pgx` and open transactions
with `pool.InTx` (nested: a savepoint), so both modules' writes commit
together on one connection and none waits for a second connection.
Work after the transaction goes through `pgxbackend.AfterEnd`, which
says whether it committed; the outbox relay is woken only after a
commit.

A success audit entry is appended as the transaction's last statement
(`BeforeCommitLast`); a failure of that append rolls the change back.
One that cannot be appended there (a head sealed by a key the role
lacks, after a rotation) is appended after the commit, retried once
after `auditing.UnknownHeadRetry`, within every pool's
`AfterEndTimeout`; if it still fails it is dropped and counted on
`aiyori_audit_entries_dropped_total` (alert `AuditEntryDropped`).

Locks follow one order: the calling module first (a group before chat's
channel, an encryption group before chat's rows, chat's holds lock
before a module's own rows on removal), a conversation's head after its
member rows, the audit chain last. A module never locks another's rows.

The api has two pools, the requests' and the outbox relay's
(`internal/app/outbox.go`); only the relay's context routes stores to
its pool (`pgxbackend.WithPool`), and the kit checks at start that both
reach the same database as the same login (`postgres.Named` with
`AlternateOf`).

## Contract and web app

`make generate` bundles `api/core.yaml` and the fragments into
`api/openapi.yaml` and generates one interface per fragment. One tag per
operation is the API key scope (ADR 0009). Each web feature
`web/src/features/<name>/` has a manifest (routes, entries, message
parts, realtime events, mocks), listed in `web/src/app/features.ts`
(`docs/explanation/frontend.md`); its texts are keys in
`web/src/i18n/locales/{en,de,es}.json`.

## Enforcement

| Rule | Checked by |
|---|---|
| the core imports no module; modules import neither `internal/app`, compliance nor the core's adapters | depguard (`.golangci.yml`) |
| a module's root and domain packages import no infrastructure and none of its adapters | depguard, `internal/checks` (`layers_test.go`) |
| only the module list imports a `wire` package; a module imports another only by its root or fakes; every module has its fragment and list line; package size; no package named after a kind of code | `internal/checks` |
| imports between modules only along `moduleEdges`; `assistant`, `connectors` and `mcp` never reach `google` or `meetings` | `internal/checks` (`modulegraph_test.go`) |
| a module's export writes exactly its declared fields | `internal/module/moduletest` |
| the erasure order | `internal/app/features/features_test.go` |
| no second connection inside a transaction | the integration tests' pool (`RefuseNestedAcquire`, `internal/app/testdb`) |

The unit tests of `internal/app` run every module's real service and
handlers without a database, using `wire/wiretest` on in-memory fakes
and the list `internal/app/features/featurestest`. Each faked store port
has one `<name>test.StoreContract`, run against the fake and the
PostgreSQL store. The steps are in the `add-module` skill.

## Consequences

- A feature is one directory, one fragment and one line per list;
  compliance and the app do not grow per module.
- `api/openapi.yaml`, `sqlc.yaml` and parts of the Caddyfile and alert
  rules are generated.
- A deletion records what each part kept in `compliance.erasures.kept`.
- A bad module setting stops the api on the failed background task
  `modules`, with every bad setting in its log.

## Alternatives weighed

- **Central wiring**: the import's cost for every feature, and nil
  pointers.
- **Runtime plugins**: one team ships one binary; outsiders extend
  through webhooks, MCP, A2A and apps.
- **Discovery by type assertion**: a wrong signature drops the module
  silently.
- **Hooks into every pipeline**: the core's order becomes the modules'
  business.
- **A module per sub-feature**: modules with no data or switch of their
  own.
- **A generated server per fragment**: scopes, limits, the MCP catalog
  and the web client read one document.
