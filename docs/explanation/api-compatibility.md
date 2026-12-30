# API compatibility and versions

The decision is [ADR 0033](../adr/0033-api-compatibility-and-versions.md); this page holds how it works and why.

Installed web apps (PWAs), API keys, MCP clients, chat integrations and
other Aiyori workspaces talk to a server that may be a release ahead.
v0.1.34 removed required fields in a patch, and PWAs still on v0.1.33
crashed; nothing compared the contract between releases.

## Overview

- **The public surface** is what a client of another release reads or
  sends: the REST API (ADR 0003), the MCP tools, the payloads of
  outgoing webhooks and slash commands and their signed callbacks, the
  A2A agent card, and the shares federation protocol between workspaces.
  The web app is a client like any other until it reloads.
- **Semantic versioning.** Only a new minor in 0.x or a major from 1.0
  may break the surface; a patch never does. Otherwise the old form
  stays beside the new one. A breaking release makes open web apps
  reload before they call the API again.
- **What breaks.** Every change oasdiff reports at level ERR against
  the last release: for REST its contract; for the rest of the surface
  `changelog surface` writes the same OpenAPI form at the tag and now,
  from the contract's webhooks (the payloads of outgoing webhooks and
  slash commands as answers a receiver reads, their replies as
  requests) and `x-endpoints` (MCP, A2A, signed webhooks, and the
  federation both ways), and from the snapshots `make generate` writes
  of what no contract describes: `api/surface/mcp-tools.json` (each
  tool's input and output schema) and `api/surface/a2a-card.json` (an
  assistant's card, each field and skill one a client may read). So a
  removed tool, skill, field or operation, or a field made required, is
  a break; `api/oasdiff-levels.txt` raises removing an optional field
  of an answer or payload to ERR, which oasdiff alone reports as INFO.
  It keeps a field added to an answer or payload at INFO, since a
  client ignores a field it does not know; oasdiff alone reports it as
  ERR in a schema that lists its fields, as ours do.
  The snapshots first exist after v0.2.1 and cannot be generated at an
  older tag (the roles that write them came later), so MCP tools and
  the A2A card are compared from the first release that has them;
  `make api-changes` says so while the last release lacks one.
- **Safe retries.** A client of another release retries what it did
  not get an answer to, so a POST takes an `Idempotency-Key` wherever a
  retry can be answered without keeping content: the same key, body and
  caller (API key, or person of a browser session) within 24 hours gets
  the first answer instead of doing it twice; the key with another body
  is 422 `idempotency-key-reused`, a key still being answered 409
  `idempotency-key-in-flight`. A server lost after the change was
  committed and before the answer was kept leaves the key locked for 2
  minutes. A post (`postMessage`, `quoteMessage`, an incoming webhook)
  names its message beside the key in its own transaction, so its retry
  gets that message and posts no second one. An incoming webhook that
  became a workflow starts its run under the key first, so the retry goes
  on with that run, whatever the run did meanwhile. Any other operation runs
  again then, so a create may be there twice: that is the limit of the
  key, and a client that must not repeat such a request looks for what it
  created before it retries after an answer lost for that long. The rule
  fails closed. The bundle adds
  the header (stated once as `IdempotencyKey` in `api/core.yaml`) to a
  POST whose every success answer has no headers and a body that holds
  no content (ids, flags, counts, times, enum values, in a schema of
  only keywords the rule knows), which is kept as it was; to one whose
  `x-idempotent` names the posted message, whose edit, deletion or
  retention replaces the kept answer; and to a create whose
  `x-idempotent: get <operationId>` names the GET that reads what it
  created (one path parameter, the same schema, checked by the bundle).
  For that one the key keeps only the created id: a retry reads it again
  through that GET as the caller, with today's checks, and answers with
  the first status, or 410 `created-gone` once it is deleted, erased,
  past retention or out of the caller's reach; a read that cannot
  answer now (5xx, 429, such as its module switched off) is passed on
  as it answered, for the client to retry; a caller whose scopes do
  not take in the read gets 403 `created-unreadable` with the id, as
  the first answer gave it. No other answer with text, a code or a link
  is kept, and neither a create's answer nor its read may hold a
  one-time secret (`internal/api` `TestNoKeptAnswerHoldsASecret`). Left
  out too: a POST that needs no sign-in or only a browser session,
  streams, or takes a file, a form or more than 1 MiB. Every key records
  who asked from the moment its lock is taken, so erasing a person
  deletes every answer kept for them, those still being answered too.
  `call_api`, `send_message`, `answer_question`, `schedule_message`, `remind_me`,
  `propose_message` and `start_workflow` take an `idempotency_key` and
  pass a key derived from it to each keyed operation they call.
- **Federation** carries a protocol version per share, because its two
  sides run different releases and talk both ways. A side sends an
  event type only to a peer whose version knows it and ignores what it
  does not know (`internal/modules/shares/README.md`).
- **Enforcement.** A breaking commit is marked `!` with a
  `BREAKING CHANGE:` footer (CONTRIBUTING.md). `make api-breaking` (in
  `make lint`) fails on an ERR change of any of these that no commit
  changing `api/` (the snapshots included) marks; `dev/release.sh`
  refuses a version that is not a new minor or major when there is a
  break. The release notes list the API changes.
- **Support.** Only the latest release gets fixes. A host upgrades
  through every minor: within a minor it may skip patches, but a new
  minor upgrades only from the latest release of the minor before
  (`FROM` in `deploy/upgrade.env`), and a rollback goes back one
  release.
- **Pre-releases** try a release on our own Compose instance first: betas
  `vX.Y.Z-beta.N` while the version's features land, then release
  candidates `vX.Y.Z-rc.N` once it is complete (N from 1, no other
  pre-release form, no beta after the first candidate). Each is checked
  as its release `vX.Y.Z` against the last release, so a pre-release of
  a patch may not break and one of a new minor may; it is ordered by
  semver before its release, gets no section of the changelog and no
  fixes, and is never the base of a check (deploy/OPERATIONS.md,
  Pre-releases).
- **The database schema** stays expand-only regardless of the version
  (AGENTS.md, `add-migration`); a breaking API release does not loosen
  it.

## Consequences

- Removing or renaming takes two releases: the old form beside the new,
  then removal in the next breaking release.
- Releases are cut from `main`, so a merged break makes the next release
  a new minor or major; a break that should not hold up patches waits on
  its branch.

## Alternatives weighed

- **Change in place**: broke installed web apps, API keys and MCP
  clients on each patch.
- **Version the path** (`/api/v2`): two contracts to serve and test; the
  release version and the reload carry the same information.
- **oasdiff's `MISSING-VERSION-BUMP`**: the release version is the tag,
  not the contract's `info.version`.
