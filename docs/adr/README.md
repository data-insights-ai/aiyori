# Architecture decisions

One decision per file, numbered: the context in a few sentences, the
decision, its consequences and the alternatives weighed, each in one or
two lines. How it is built in detail belongs in the code and in
`docs/explanation/`, not here. When a decision changes, rewrite its ADR
to the new decision; do not add a second ADR beside it or a note that
amends it. Git keeps the history. A removed ADR leaves a gap in the
numbers; its number is not used again.

| ADR | Decision |
|---|---|
| [0001](0001-structure.md) | Ports and adapters by domain, one composition root, rho-kit for infrastructure |
| [0002](0002-frontend-separate-from-the-api.md) | The web app is its own image, served by Caddy or a CDN |
| [0003](0003-api-contract.md) | OpenAPI first, with generated server and client |
| [0004](0004-internal-mtls.md) | Mutual TLS inside, one certificate per workload |
| [0005](0005-assistants-and-billing.md) | Assistants are users; the trigger decides who sees the result and who pays |
| [0006](0006-end-to-end-encryption.md) | End-to-end encrypted channels with MLS; members' browsers decide trust |
| [0007](0007-redis-and-postgres.md) | PostgreSQL for state and jobs, Redis for what may be lost |
| [0008](0008-passkeys-and-server-side-sessions.md) | Passkeys, invitations and server-side sessions |
| [0009](0009-api-keys-and-scopes.md) | API keys with scopes from the contract; creating access needs a browser session |
| [0010](0010-agent-capabilities.md) | Assistants get MCP connectors, skills, hooks and sandboxed workers |
| [0011](0011-audit-log.md) | An append-only audit log on an HMAC chain |
| [0012](0012-notifications.md) | Notifications are a core of their own, fed through the outbox |
| [0013](0013-egress.md) | Outside calls go over their own network, each checked at connect time |
| [0014](0014-user-groups.md) | User groups: mentioned as people, added or linked to channels |
| [0015](0015-single-sign-on.md) | OpenID Connect and SAML beside passkeys |
| [0016](0016-retention-and-personal-data.md) | Retention, export of a person's data, account deletion |
| [0017](0017-shared-channels-and-link-previews.md) | Channels shared with another Aiyori; link previews through the egress guard |
| [0018](0018-feature-modules.md) | Features are compiled-in modules registered in one list |
| [0019](0019-guests.md) | Guests see only the channels they are invited to, until an end date |
| [0020](0020-provisioning.md) | Provisioning over SCIM, one connection per sign-on provider |
| [0021](0021-kubernetes.md) | Kubernetes beside Compose, with the same hardening |
| [0023](0023-legal-hold-and-ediscovery.md) | Legal holds and a signed eDiscovery export |
| [0024](0024-system-messages.md) | System messages are records without text |
| [0025](0025-licensing.md) | PolyForm Internal Use with an additional permission, contributions under a CLA |
| [0028](0028-release-trust.md) | A release is trusted as a reviewed commit on main, built and signed by the release workflow |
| [0029](0029-person-first-connectors.md) | People connect their own accounts; no domain-wide delegation |
| [0030](0030-assistant-workspace.md) | Assistants get files per conversation, commands in the sandbox and the web |
| [0031](0031-always-allow.md) | A person chooses how much an assistant may do without asking |
| [0032](0032-realtime-and-sync.md) | Positions per conversation for sync; pushes only hint |
| [0033](0033-api-compatibility-and-versions.md) | Semver for the public API; a break only in a new minor or major |
| [0034](0034-many-instances-on-one-platform.md) | Many instances on one platform, each with its own namespace, keys and database |
| [0035](0035-oauth-for-mcp-clients.md) | MCP clients connect with OAuth 2.1 as the person's own service account, with consent per scope |
| [0036](0036-encrypted-backups-carry-their-secrets.md) | Encrypted backups carry the secrets their data needs; only the age identity is kept apart |
| [0037](0037-workflows.md) | Workflows are one trigger and steps on River, doing exactly what their owner may, directly where it can be undone |
| [0038](0038-channel-document-and-polls.md) | Documents of blocks in conversations, the channel document as the first of them, and polls as messages with a form |
| [0037](0037-assistant-templates.md) | An assistant template is a versioned bundle of an assistant, workflows and skills, applied through the existing operations as the applier |
| [0039](0039-assistant-templates.md) | An assistant template is a versioned bundle of an assistant, workflows and skills, applied through the existing operations as the applier |
| [0039](0039-assistant-templates.md) | An assistant template is a versioned bundle of an assistant, workflows, skills and documents, shipped or written by members, applied through the existing operations as the applier |
| [0039](0039-assistant-templates.md) | An assistant template is a versioned bundle of an assistant, channels, workflows, skills and documents, shipped or written by members, applied through the existing operations as the applier |
