# 0033 API compatibility and versions

## Context

Installed web apps, API keys, MCP clients, integrations and other
Aiyori workspaces talk to a server that may be a release ahead. v0.1.34
removed required fields in a patch and broke installed web apps.

## Decision

- **The public surface** is REST, the MCP tools, outgoing webhook and
  slash-command payloads, the A2A card and the shares federation.
- **Semantic versioning**: only a new minor in 0.x or a major may break
  it; a patch never does, and a breaking release makes open web apps
  reload. oasdiff compares the contract and snapshots of the rest
  against the last release (`make api-breaking`); a break is marked `!`
  with `BREAKING CHANGE:`.
- **Safe retries**: a POST takes an `Idempotency-Key` wherever a retry
  can be answered without keeping content.
- Only the latest release gets fixes; a host upgrades through every
  minor, and the schema stays expand-only regardless.

How it works: [API compatibility and versions](../explanation/api-compatibility.md).

## Consequences

- Removing or renaming takes two releases.
- A merged break makes the next release a new minor or major.

## Alternatives

- **Versioned paths** (`/api/v2`): two contracts to serve and test.
- **Change in place**: broke clients on each patch.
