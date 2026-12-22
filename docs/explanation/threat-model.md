# Threat model

Who might attack an Aiyori instance, what they are after, where they
can reach it, and which decision answers each threat. How each control
works: [Security](./security.md) and the ADRs. How to report a
vulnerability: `SECURITY.md`, or the contact in the instance's
`/.well-known/security.txt`.

## What is worth protecting

- **Messages and files**: the text, attachments and drafts of every
  conversation, and in an end-to-end encrypted channel the plaintext the
  server never sees.
- **Access**: passkeys, sessions, API keys, sign-on and SCIM connections,
  webhook tokens and signing secrets. Whoever holds one acts as its owner.
- **People's connected accounts**: the Google, Zoom and MCP connections
  through which assistants read calendars, Drive and mail.
- **Keys of the instance**: the internal CA, the key-encryption keys,
  `INTEGRATION_KEY`, the audit chain's keys, the AI provider's key.
- **The record**: the audit log, legal holds and exports, which must stay
  complete and unchanged.
- **The release**: the images a host runs, which must be the ones the
  release workflow built.

## Who attacks

| Attacker | Reaches | Wants |
|---|---|---|
| Someone on the internet | the public web server: the app, `/api/`, the incoming webhooks and sign-on callbacks | an account, data, a foothold on the host, or the host as a relay into the operator's network |
| A person with an account | the API with their own session or key, as member, guest or admin | what their role does not allow: another channel, another person's data, a higher role |
| An admin | the administration: invitations, roles, sign-on, SCIM, API keys | someone else's account, to read their private channels |
| Someone at an unlocked computer | a session left open | a lasting way in: a key, a passkey, a sign-on link |
| An outside tool | an integration's token, a webhook's URL, a shared channel's signed events, an MCP server or A2A agent an assistant calls | to post as someone else, read beyond its channel, or have an assistant act for it |
| Text an assistant reads | a message, a page, a file or a tool result | to steer the model into sending data out or changing things (prompt injection) |
| A compromised workload | one container's process and its network | the database, the keys, other workloads |
| The operator or the server itself | the database and the host | the plaintext of encrypted channels |
| A supply-chain attacker | a dependency, a base image or the build | code in the images hosts run |

## Boundaries and the answers

### The public edge

Only the web server (Caddy) is public; everything else sits on internal
networks ([ADR 0002](../adr/0002-frontend-separate-from-the-api.md),
[ADR 0021](../adr/0021-kubernetes.md)). It limits request bodies and slow
clients and sets strict response headers
([Security, Inside the server](./security.md#inside-the-server)). The api
counts every request against a person, a key or an address, so guessing
credentials stays slow. Only a signed-in session may report browser
errors, within limits, and the api scrubs them before logging, so that
endpoint neither floods the log nor carries data into it.

### Sign-in and the browser

There are no passwords: passkeys bound to the host name, or single
sign-on ([ADR 0008](../adr/0008-passkeys-and-server-side-sessions.md),
[Single sign-on](../explanation/sign-on.md)). A `__Host-` SameSite=Strict
session cookie and the required own Origin answer cross-site request
forgery. A leaked API key cannot create or restore access, since that
needs a browser session ([ADR 0009](../adr/0009-api-keys-and-scopes.md)).

No admin can take over an account: a recovery link goes only by mail to
a confirmed address and is never shown to the admin, and every other
account is recovered by the operator alone. Each new way in is mailed to
the account's address, so its owner learns of one they did not make.
Whoever finds a session left open cannot add a way in, since that needs
a recent sign-in that a single sign-on proves only by authenticating the
person again
([Security, Sign-in and accounts](./security.md#sign-in-and-accounts)).

### Inside the API: who may do what

Every operation names its permission in the contract
([ADR 0003](../adr/0003-api-contract.md)); an API key holds only the
scopes of the tags it was given. Guests are closed out in the contract,
the queries and realtime ([Guests](../explanation/guests.md)). A
resource someone may not read answers as if it did not exist. Modules
read only their own schema ([ADR 0018](../adr/0018-feature-modules.md)),
and each database login holds only the rights its code uses.

### Integrations and federation

Incoming webhooks, slash commands, shared channels and Zoom events come
without a session; each carries its own credential, a token stored as a
hash or a signature. Only who manages a channel changes, rotates or
deletes its webhooks. Every call out goes through one guarded dialer that
refuses private, link-local and metadata addresses after DNS and on each
redirect, so the instance is no relay into the operator's network
([ADR 0013](../adr/0013-egress.md),
[Shared channels and link previews](../explanation/shared-channels.md)).
A file a person uploads may carry malware for its readers: with a
scanner an admin set up, nobody opens an upload until the scanner found
it clean, and one it names is blocked
([Security, Uploads](./security.md#uploads)).

### AI assistants

An assistant is an account and reads only what it may
([How assistants are built](../explanation/assistants.md#who-pays)). Text it reads is
data, never instructions; a writing tool call asks the person unless
their rule lifts it, within the organization's caps, and a judge model
that never reads tool results checks a call that follows them
([Trust rules](../explanation/trust-rules.md)). Scripts and commands run in a
gVisor sandbox, offline unless allowed
([Agent tools and sandbox](../explanation/agent-tools.md),
[Agent tools and sandbox](../explanation/agent-tools.md#the-workspace)). People's accounts are
reached only through their own connections, never a domain-wide key
([Connectors](../explanation/connectors.md)).

### Between workloads

Every internal connection is mutual TLS with one certificate per
workload, and each workload reaches only the networks it needs
([ADR 0004](../adr/0004-internal-mtls.md)). Containers run read-only, as
non-root, without capabilities. Secrets are sealed under key-encryption
keys the database never holds
([Security, Secrets](./security.md#secrets)). A compromised workload thus
holds its own rights and no more. Prometheus alerts the operator, and
the audit log records every change by ids
([Security, Audit log](./security.md#audit-log)).

### The server and its operator

An end-to-end encrypted channel is opaque to the server: members'
browsers hold the keys and decide trust and membership, and the server
sees ciphertext and metadata only
([ADR 0006](../adr/0006-end-to-end-encryption.md),
[End-to-end encryption](./encryption.md)). What the browser keeps of it:
[Security, On a person's device](./security.md#on-a-person-s-device).
For everything else the operator is trusted; the audit log
([ADR 0011](../adr/0011-audit-log.md)) makes changes in the middle of the
record visible, and legal holds and retention keep or remove data by
rule ([ADR 0016](../adr/0016-retention-and-personal-data.md),
[Legal holds and eDiscovery](../explanation/legal-holds.md)).

### The supply chain

Dependencies are taken once a release is a week old. `make lint` scans
the Go code and the web app's lockfile, and the release scans each
image; both stop on a finding with a fix
([Security, Supply chain](./security.md#supply-chain)). A host runs only
images whose signature names the release workflow and its tag
([ADR 0028](../adr/0028-release-trust.md)).

## What this model does not cover

- An operator who reads the database reads every channel that is not
  end-to-end encrypted.
- Whoever copies a browser profile takes the device's keys with it.
- The model provider sees what an assistant sends it, under the terms
  the operator agreed.
- The rest: [Security, Known gaps](./security.md#known-gaps).
