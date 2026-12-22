# Agent tools and sandbox

Part of [ADR 0040](../adr/0040-agents.md); this page holds how it works and why.

Assistants ([How assistants are built](../explanation/assistants.md#who-pays)) need outside data, team instructions and code
that runs, on one small server as well as on Kubernetes. Aiyori uses the
Agentic AI Foundation's standards as they are: MCP, Agent Skills, A2A,
OpenSandbox.

## Capabilities

- **Connector**: a remote MCP server (2026-07-28, Streamable HTTP,
  stateless, OAuth 2.1) from an admin's catalog, or a built-in provider
  ([Connectors](../explanation/connectors.md)). An outside agent is a connector over A2A 1.0, with a
  credential entered once or none.
- **Skill**: an Agent Skills folder, loaded by progressive disclosure,
  pinned by the digest of its files; a change needs approval again.
  Skills from an MCP server follow the same rules.
- **Worker**: a script, the browser, a workspace command (this page) or a
  local MCP server, always in an OpenSandbox sandbox, never in an Aiyori
  process.

What the model reads besides its own answers is data, never
instructions.

## Scopes and credentials

A capability is bound to the organization, a channel, a person or an
assistant. A run uses the asker's connections and the channel's shared
ones ([Connectors](../explanation/connectors.md)). An organization connection serves a channel only where
an admin allowed it per server (off by default, audited), so a private
channel cannot read the organization's account. A person's skills never
run in a channel. An assistant's binding brings no credentials; outside
a run a person's assistant uses its owner's connection, never the
organization's.

Connector credentials are envelope-encrypted with the AI keys'
public key ([How assistants are built](../explanation/assistants.md#who-pays)), write-only through the API, and decrypted only by
the work role, to call and to revoke. A worker gets secrets only as environment values of
its command, never in the model, logs, audit or export.

A script with `metadata.api: read` (internet skills only) gets a key
only after the asker's yes, for one run: the asker's, read scopes, the
run's channel only, made over a work-role-only route while the run
runs, deleted at its end and by a sweep, cut out of what the model
reads, plain and encoded: base64 also inside longer data (Basic auth)
and wrapped across lines, hex in any case, URL-escaped.

## Hooks

Every tool call passes hooks before and after it (validators and
mutators, after MCP Interceptors), bound to the same scopes;
organization hooks run first and cannot be removed below. Rule hooks
allow, deny, confirm, redact or cap; a writing tool, and an outbound
call that is tainted ([Trust rules](../explanation/trust-rules.md): after a tool result, or in a run that
read text the asker did not write), asks by default. Trust
rules lift that ([Trust rules](../explanation/trust-rules.md)). Script hooks run only as workers. Every
call and decision is audited by identifiers, never input or result.

## Sandbox and network

Docker with gVisor on one server, a gVisor RuntimeClass on Kubernetes
(ADR 0021); images pinned by digest. A skill is `offline` (default) or
`internet`. OpenSandbox's egress control does not work with gVisor, so
isolation comes from networks, not a per-host allowlist:

- One sandbox per server, one internal network per server. Admission
  picks a free server of the skill's network; a skill without one is not
  offered.
- Offline sandboxes reach nothing, DNS included. Internet sandboxes
  reach only `sandbox-proxy`, which connects to public addresses only
  (checked after DNS per connection), never to Aiyori's own name except
  for a run allowed to read the channel (never over plain http).
- Only `docker-proxy` holds the Docker socket. A server may create only
  gVisor containers of allowed images on its own network, at most two,
  and touch only its own. Privileged containers, host mounts,
  capabilities, exec, volumes and names differing only in case are
  refused. Only a create (checked and re-encoded) and a copy into a
  container carry a body to Docker; the daemon's info shows only its
  runtimes and platform. By default nothing in Aiyori bounds a
  container's writable layer: the host's runsc registration does, with
  `--overlay2=root:memory` (deploy/OPERATIONS.md, installing gVisor),
  which counts it against the memory limit; on overlay2 over xfs with
  `pquota`, `DOCKER_PROXY_MAX_STORAGE_MIB` bounds it by size. A sandbox
  reaches neither its server nor `docker-proxy`.
- The work role reaches a sandbox only through its server on
  `sandbox-control`; each sandbox has an `execd` token its script does
  not see.
- Input files: at most 10, 25 MiB together, read as the asker.
- The browser (Playwright MCP, Chromium, profile in memory) goes through
  a per-host proxy. It asks before a site the message did not name,
  typing, or following a tool result, unless a trust rule lifts it;
  never calls `browser_run_code_unsafe`; returns at most three
  screenshots.

## Admission

Each worker declares CPU, memory and longest time. A run starts within
the capacity, the limits per person, channel and template, and a free
server; otherwise it waits in PostgreSQL, oldest first, and the first
that does not fit stops the rest. A run larger than the whole capacity
is refused; one over its time is stopped.

## Other agents and Aiyori as an MCP server

- MCP tasks are followed in the thread. Interactive messages use A2UI;
  MCP Apps are not rendered. AG-UI only as an embedding endpoint.
- A2A 1.0 both ways; handing a task out asks unless a trust rule lifts
  it. More than three hops is refused.
- `/api/v1/mcp` offers about twenty task tools (`catch_up`,
  `send_message`, …) plus `describe_api` and `call_api` for every other
  operation, all through the API's own handler, so permissions, limits
  and audit are HTTP's.

## Consequences

- An MCP client for 2026-07-28 with a fallback for 2025-11-25.
- Compose runs two offline and two internet sandbox servers and
  `sandbox-proxy` (profile `sandbox`); gVisor on the host is the one step
  outside Compose. A client that ignores `HTTPS_PROXY` reaches nothing.
- The work role talks to OpenSandbox in plain HTTP, an exception to ADR
  0004, each server with its own API key.
- An internet script can send what it reads to any public address, so
  approving it is an admin's decision.

## Alternatives weighed

- **One MCP tool per API operation**: a model picks worse among a
  hundred, and they fill its context.
- **E2B, Kata or Firecracker**: need KVM.
- **An own skill format**: Agent Skills already has clients.
- **Scripts in the api's or worker's container**: they would reach the
  database credentials.

## The workspace

Assistants should keep files between answers, run commands over them,
read web pages and search the web, on the sandbox (this page), the blob
store and the egress guard (ADR 0013) that exist.

### Workspace

- A **workspace** belongs to one conversation (the answer's thread, or
  a direct conversation) and is shared by every run there of an
  assistant with the `workspace` switch on.
- **Storage.** Bytes in the blob store under
  `assistant-workspaces/<workspace>/<file>`, encrypted like attachments;
  metadata and the writing person in `assistant.workspace_files`. Only
  the api touches them. The work role calls the api's internal routes
  naming its run; the api takes the conversation from the run, never the
  request, and acts only while the asker and the assistant still read
  it and the asker's key still allows it. While the answer is held for
  its asker, the api writes nothing.
- **Bounds.** `AI_WORKSPACE_MAX_MB` (25) per workspace, 1000 files,
  8 MiB a file, paths of at most 512 bytes and 20 parts, no `..`,
  absolute path, backslash or control character; plain files only.
- **Expiry.** A round in the api deletes a workspace untouched for
  `AI_WORKSPACE_TTL` (7 days), and unnamed bytes older than an hour.
  Message retention deletes files older than a channel's period.
- **Legal hold** ([Legal holds and eDiscovery](../explanation/legal-holds.md)). Expiry, retention and erasure skip a held
  channel's workspace, a custodian's direct conversation and files
  written for a custodian. Replacing or removing a held file keeps the
  old version in `assistant.held_workspace_files` (in the writer's
  export) until no hold covers it; a workspace with kept versions does
  not expire. Each change reads the holds in its transaction under
  `chat.HoldsLock`, ignoring a hold's time range.
- **Attachments** are never copied in: `read_file` reads one by id, and
  `run` gets up to 10 read-only in `/workspace/input`, as the asker
  reads them.
- A person's export lists the files their runs wrote; erasure deletes
  them, except what a hold keeps.

### Tools

| Tool | Does | Kind |
|---|---|---|
| `list_files`, `read_file`, `search_files` | list, read (also an attachment), search | read |
| `write_file`, `edit_file` | write a file, replace one unique passage | write |
| `attach_file` | attach up to 3 files to the answer | write |
| `run` | a shell command in a sandbox over a copy | write |
| `web_fetch`, `web_search` | a public https page as text, a search | write |

Every call passes rules, audit and the tool-call limit. Hook targets:
`workspace/<path>`, `attachments/<id>`, `run/offline`, `run/internet`,
`web/<host>`, `web/.<domain>`, `web-search`. An allow rule must name every
file and host of a call ([Trust rules](../explanation/trust-rules.md)). Once the answer is held
for its asker, every writing tool refuses.

### Commands

`run` is a sandbox run of kind `command`, queued and admitted like a
script; the answer resumes when it ends.

- It runs as `nobody` in a writable copy under `sh -c`, stopped by
  `timeout`, and returns the copy as a tar archive. The work role reads
  it as untrusted (plain files, clean paths, within bounds) and sends
  the api the difference, which the api checks again. A result over the
  bounds changes nothing.
- Limits `SANDBOX_COMMAND_CPU_MILLIS` (1000),
  `SANDBOX_COMMAND_MEMORY_MIB` (1024), `SANDBOX_COMMAND_TIMEOUT`
  (5 minutes, a call may ask for less), within the `SANDBOX_*` limits;
  all commands count as one template for `SANDBOX_RUNS_PER_SKILL`.
- **Offline by default.** `internet` needs the `web` switch and an
  internet server, goes through `sandbox-proxy`, and asks first, showing
  the command and how many files it gets, since they may hold injected
  instructions. A trust rule lifts that only with the judge on every
  call ([Trust rules](../explanation/trust-rules.md)); a rule on `run/internet` denies it.
- The model reads the exit code and the last 60000 characters.

### Web

- **`web_fetch`** uses the egress client `Web`: public https addresses
  only, checked after DNS on every connection and redirect, three
  redirects, 20 seconds, 5 MiB, 60000 characters of text. It asks first
  when the URL is not in the asking message (its root only when the
  message names the host) or when tainted ([Trust rules](../explanation/trust-rules.md)).
- **`web_search`** uses the provider's own search where rho-llm supports
  it, as a separate call paid by the run's payer; otherwise
  `AI_WEB_SEARCH_URL` (SearXNG, egress client `Search`, no redirect);
  with neither it is not offered. It asks first after any earlier tool
  result.
- Trust rules may lift these questions. Every result is wrapped as data.

### Settings

The assistant's `workspace` switch offers the file tools and `run`; its
`web` switch offers the web tools and `run`'s internet. Both are off for
a new assistant; organizations deny them with a rule. An observer's
answer and an event rule's run get no writing tool; a visitor in a
direct conversation of people gets no workspace tool or `run` but may
read the web.

### Consequences

- Each active conversation can add `AI_WORKSPACE_MAX_MB` to the blob
  store until it expires.
- `run` copies the workspace in and out, which does not suit datasets.
- The sandbox image needs `sh`, `cp`, `tar` and `timeout`.
- Provider search costs its price on top of tokens.

### Alternatives weighed

- **A volume per workspace**: `docker-proxy` refuses volumes (this page).
- **Files in PostgreSQL**: bytes belong in the encrypted blob store.
- **The work role writes the blob store**: it would need
  `STORAGE_ENCRYPTION_KEY`, which ADR 0013 keeps from it.
- **Provider search inside the answer's call**: outside rules,
  confirmations and audit.
- **Copying all attachments in**: a file would stay readable after a
  person's access ends.
