# Architecture decisions

One decision per file, numbered: the context in a few sentences, the
decision, its consequences and the alternatives weighed, each in one or
two lines. How it is built in detail belongs in the code and in
`docs/explanation/`, not here. When a decision changes, rewrite its ADR
to the new decision; do not add a second ADR beside it or a note that
amends it. Git keeps the history. A removed ADR leaves a gap in the
numbers; its number is not used again. Release plans live in tickets
(`tasks/`) and `CHANGELOG.md`, not in an ADR.

| ADR | Decision |
|---|---|
| [0001](0001-structure.md) | Ports and adapters by domain, one composition root, rho-kit for infrastructure |
| [0002](0002-frontend-separate-from-the-api.md) | The web app is its own image, served by Caddy or a CDN |
| [0003](0003-api-contract.md) | OpenAPI first, with generated server and client |
| [0004](0004-internal-mtls.md) | Mutual TLS inside, one certificate per workload |
| [0006](0006-end-to-end-encryption.md) | End-to-end encrypted channels with MLS; members' browsers decide trust |
| [0007](0007-redis-and-postgres.md) | PostgreSQL for state and jobs, Redis for what may be lost |
| [0008](0008-passkeys-and-server-side-sessions.md) | Passkeys, invitations and server-side sessions |
| [0009](0009-api-keys-and-scopes.md) | API keys with scopes from the contract; creating access needs a browser session |
| [0011](0011-audit-log.md) | An append-only audit log on an HMAC chain that only the api writes |
| [0013](0013-egress.md) | Outside calls go over their own network, each checked at connect time |
| [0016](0016-retention-and-personal-data.md) | Retention, export of a person's data, account deletion |
| [0018](0018-feature-modules.md) | Features are compiled-in modules registered in one list |
| [0021](0021-kubernetes.md) | Kubernetes beside Compose, with the same hardening |
| [0025](0025-licensing.md) | PolyForm Internal Use with an additional permission, contributions under a CLA |
| [0028](0028-release-trust.md) | A release is trusted as a reviewed commit on main, built and signed by the release workflow |
| [0032](0032-realtime-and-sync.md) | Clients pull positions per conversation; pushes only hint |
| [0033](0033-api-compatibility-and-versions.md) | Semver for the public API; a break only in a new minor or major |
| [0034](0034-many-instances-on-one-platform.md) | Many instances on one platform, each with its own namespace, keys and database |
| [0036](0036-encrypted-backups-carry-their-secrets.md) | Encrypted backups carry the secrets their data needs; only the age identity is kept apart |
| [0037](0037-workflows.md) | Workflows run on their own, doing exactly what their owner may, directly where it can be undone; templates bundle them |
| [0038](../explanation/documents-and-polls.md) | People write documents together through ProseMirror steps the server orders |
| [0040](0040-agents.md) | Agents are asked and workflows run on their own; an agent is one thing, hosted or external, with one addressing and a context grant per invocation |
