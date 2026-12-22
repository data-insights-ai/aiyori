# Architecture

Aiyori is one Go binary that runs in several roles. Behind a Caddy web
server, the api role answers requests from browsers and agents; the work
role runs background jobs such as assistants' answers. PostgreSQL holds
all state, Redis holds what may be lost, and a blob store holds files
that the api encrypts. Every internal connection uses mutual TLS with
one certificate per workload. A change writes an outbox message in its
own transaction; the relay passes it to browsers, which refetch through
the API.

Decisions and their alternatives are in `docs/adr/`; the folder layout
is in `docs/reference/folder-structure.md`; security controls are in
[Security](./security.md).

## Services

```
             browser (HTTPS, HTTP/3)
                    │
          ┌─────────▼─────────┐  network: public, edge
          │ web (Caddy)       │  static web app, TLS for the public name
          └─────────┬─────────┘
                    │ mTLS (web certificate)
          ┌─────────▼─────────┐  network: edge, db, cache, egress
          │ api (aiyori)      │  REST API, realtime, MCP;
          └────┬─────────┬────┘  egress: integrations, sign-on, previews (ADR 0013)
   mTLS (api)  │         │  mTLS (api) + ACL user
     ┌─────────▼───┐ ┌───▼─────────┐
     │ postgres    │ │ redis       │  networks: db / cache
     └─────────▲───┘ └───▲─────────┘
   mTLS (work) │         │  mTLS (work) + ACL user
          ┌────┴─────────┴────┐  network: db, cache, egress
          │ work (aiyori)     │  background jobs: answers, commands, purge;
          └───────────────────┘  egress: model provider (ADR 0013)

  certs: issues and renews every workload certificate (no network)
  migrate: applies migrations as the schema owner, then exits
```

Every role is the binary `cmd/aiyori` with a role argument (`serve`,
`work`, `migrate`, `certs`, `health` and the operator's commands).

| Role | Does |
|---|---|
| `serve` (api) | answers requests, relays the outbox to realtime, runs the rounds of due items and deliveries, sends uploads to the malware scanner an admin set up (it alone holds the storage key), enqueues jobs |
| `work` | runs the jobs: assistants' answers and slash commands, workspace search vectors, the attachment purge. It holds the AI provider keys and serves no request. |
| `migrate` | applies the migrations as the schema owner, then exits |
| `certs` | issues and renews every workload certificate, without network |

| Image | Holds |
|---|---|
| `aiyori` | the binary on distroless |
| `aiyori-web` | Caddy with the built web app and the documentation of the same version at `/docs/`; separate so it can be served from a CDN (ADR 0002) |
| `aiyori-postgres` | PostgreSQL with pgvector for the workspace search |

## Inside the binary

| Package | Holds |
|---|---|
| `internal/app` | the composition root: configuration, rho-kit's application, the wiring of the cores, and the modules from the module list plugged into the core's slots (ADR 0001, ADR 0018). The only package that imports the cores' adapters. |
| `internal/<core>` | `identity`, `chat`, `notify`, `audit`, `compliance`, `realtime`: domain, service and ports, with their adapters (`httpapi/`, `postgres/`, `redis/`). `audit`'s store is rho-kit's audit log; `realtime` is the Centrifuge node the api runs. |
| `internal/modules/<name>` | a feature module: its root package, its private `internal/` parts and adapters, and `wire/module.go` |
| `internal/module` | the slots between core and modules |
| `internal/api` | generated from the contract: types and the strict server interface |
| `internal/pki` | the internal certificate authority |
| `internal/checks` | repository rules as tests |

Every module, and a part a module declares (the assistants' runs, web
search, connectors and sandboxes), has a kill switch (`internal/app/switches`):
an admin turns it off at runtime (`setSwitch`, audited), the operator
holds it off with `SWITCHED_OFF`. A switch-off reaches every api and work
process through PostgreSQL `NOTIFY`. While off, the module's operations
and public endpoints answer `switched-off` (503), its queues are paused
(those the database switches off, recorded so an operator's pause stays),
its periodic tasks and the rounds of its background loops wait, and its
slash commands, assistant and MCP tools are not offered; a part is asked
by its module (`Core.On`). A loop is never stopped: `module.Core` gives
its task the switch, and `module.Every`, `Round` and `Gated` skip a round
while it is off (`module.Open`). A loop that deletes data at its time to
live is marked `module.Cleanup` (a periodic task, `Work.Cleanups`) and
runs whatever the switch says. Requests under way finish. The core
ports a module implements keep answering, except that a switched-off
`groups` changes no membership by a sign-in's group claim. `holds`,
`encryption` and `invocations` are always on: stopping them would lose a
hold, lock members out of encrypted conversations or leave agent calls
without their log and grant. A switched-off `delivery` sends
no push, digest or notice mail meanwhile; invitation and recovery mails
still go out, since they create or restore access (its `AccountMail`
port). What outside senders deliver to a switched-off module is refused,
not kept.

The modules `mcp` and `agents` serve MCP, A2A and AG-UI to API keys;
each call is an operation's own request, so scopes and channels decide
as over HTTP ([Agent tools and sandbox](../explanation/agent-tools.md)). Infrastructure comes from
[rho-kit](https://github.com/bds421/rho-kit): lifecycle, HTTP stack,
health, PostgreSQL, Redis, outbox, Centrifuge, sessions, storage, MCP.

The [code tour](code-tour.md) follows one message through these
packages; the [glossary](../reference/glossary.md) names the words they
use.

## Data

| Store | Holds |
|---|---|
| PostgreSQL | all state. Each core and module has its own schema, migration set and version table. A module reads only its own schema and calls another through its service, which joins the caller's transaction through the context (ADR 0018). Migrations are expand-only (AGENTS.md). |
| Redis | what may be lost: Centrifuge's broker, presence and typing, budgets, rate limits, slash command answers. No persistence (ADR 0007). |
| Blob store | attachments, avatars and custom emoji, on disk or S3 (`STORAGE`), encrypted by the api. Downloads go through the API, which checks access. |

- **Three logins**, each with its workload certificate and no password
  (ADR 0004): `aiyori_migrate` owns every schema; `aiyori_app` (api) and
  `aiyori_work` (work) hold exactly the rights their migrations grant
  (`internal/app/migrations/rights*.txt`).
- **Jobs** run on River in PostgreSQL, enqueued in the transaction of the
  change that causes them. The api's client works only module queues and
  never leads; the work role leads the periodic jobs.
- **Due items** (scheduled messages, reminders, assistant tasks) are rows
  every api replica claims with `SKIP LOCKED`, due by the database's
  clock.
- **Deliveries** of outgoing webhooks and shared channels have their own
  queues, taken with a lease and retried with backoff (`internal/egress`).
  An outgoing webhook's delivery and a slash command's call are also an
  invocation of the integration's agent in the one log of agents' calls
  (ADR 0040, module `invocations`).
- **Notifications**: a producer writes a request into the outbox in the
  transaction of its change; the relay hands it to notify, which stores
  one per person ([Notifications](../explanation/notifications.md)).
- **Audit log**: rho-kit's HMAC-chained log in the schema `audit`, which
  the app login may only add to and read (ADR 0011).
- **Imports from Mattermost** run as River jobs in the api, which alone
  holds the storage key for their archive.

## Realtime

A change writes an outbox message in its own transaction; the relay
publishes it to Centrifuge when the commit's `NOTIFY` wakes it. The
message names what changed, never its content; the browser invalidates
the matching queries and refetches through the API, so permissions are
checked in one place and a missed message costs a refetch. The browser
never polls.

| Topic | Who receives |
|---|---|
| `channel:<id>` | who has the conversation on screen: every change of it |
| `user:<id>` | one person, subscribed by the server: what concerns them, their small conversations' positions (`channel.advanced`), threads they follow (`thread.advanced`) |
| `head:<id>` | members of a conversation of 100 or more, subscribed by the server, and keys limited to the channel: its positions, at most every two seconds |
| `directory` | everyone: a name, profile, avatar or group changed |
| `public-channels` | everyone: public channels, commands, emoji |

Every change of a conversation takes its next position
(`chat.channel_heads`) in its own transaction and is kept, as
identifiers, for `listChannelChanges`. `syncChanges` returns what moved
since a cursor, so browsers, keys and agents catch up instead of
reloading. Who is told is in the change's outbox headers
(`internal/chat/changes`). Typing and presence skip the outbox. Topics,
positions, cursors, recovery, reconnecting, presence and typing:
[ADR 0032](../adr/0032-realtime-and-sync.md).

## API

`api/openapi.yaml` is the contract, bundled by `make generate` from
`api/core.yaml` and each module's `api/modules/<name>.yaml`. The Go server
types and the TypeScript client are generated from it; the web app's
mocks follow it, so the front end can be built without the backend
(ADR 0003).
