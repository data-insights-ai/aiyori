# 0010 Assistant capabilities

## Context

Assistants (ADR 0005) need outside data, team instructions and code
that runs, on one small server as well as on Kubernetes. Aiyori uses the
Agentic AI Foundation's standards as they are: MCP, Agent Skills, A2A,
OpenSandbox.

## Decision

### Capabilities

- **Connector**: a remote MCP server (2026-07-28, Streamable HTTP,
  stateless, OAuth 2.1) from an admin's catalog, or a built-in provider
  (ADR 0029). An outside agent is a connector over A2A 1.0, with a
  credential entered once or none.
- **Skill**: an Agent Skills folder, loaded by progressive disclosure,
  pinned by the digest of its files; a change needs approval again.
  Skills from an MCP server follow the same rules.
- **Worker**: a script, the browser, a workspace command (ADR 0030) or a
  local MCP server, always in an OpenSandbox sandbox, never in an Aiyori
  process.

What the model reads besides its own answers is data, never
instructions.

### Scopes and credentials

A capability is bound to the organization, a channel, a person or an
assistant. A run uses the asker's connections and the channel's shared
ones (ADR 0029). An organization connection serves a channel only where
an admin allowed it per server (off by default, audited), so a private
channel cannot read the organization's account. A person's skills never
run in a channel. An assistant's binding brings no credentials; outside
a run a person's assistant uses its owner's connection, never the
organization's.

Connector credentials are envelope-encrypted with the AI keys'
public key (ADR 0005), write-only through the API, and decrypted only by
the work role, to call and to revoke. A worker gets secrets only as environment values of
its command, never in the model, logs, audit or export.

A script with `metadata.api: read` (internet skills only) gets a key
only after the asker's yes, for one run: the asker's, read scopes, the
run's channel only, made over a work-role-only route while the run
runs, deleted at its end and by a sweep, cut out of what the model
reads, plain and encoded: base64 also inside longer data (Basic auth)
and wrapped across lines, hex in any case, URL-escaped.

### Hooks

Every tool call passes hooks before and after it (validators and
mutators, after MCP Interceptors), bound to the same scopes;
organization hooks run first and cannot be removed below. Rule hooks
allow, deny, confirm, redact or cap; a writing tool, and an outbound
call that is tainted (ADR 0031: after a tool result, or in a run that
read text the asker did not write), asks by default. Trust
rules lift that (ADR 0031). Script hooks run only as workers. Every
call and decision is audited by identifiers, never input or result.

### Sandbox and network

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

### Admission

Each worker declares CPU, memory and longest time. A run starts within
the capacity, the limits per person, channel and template, and a free
server; otherwise it waits in PostgreSQL, oldest first, and the first
that does not fit stops the rest. A run larger than the whole capacity
is refused; one over its time is stopped.

### Other agents and Aiyori as an MCP server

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

## Alternatives

- **One MCP tool per API operation**: a model picks worse among a
  hundred, and they fill its context.
- **E2B, Kata or Firecracker**: need KVM.
- **An own skill format**: Agent Skills already has clients.
- **Scripts in the api's or worker's container**: they would reach the
  database credentials.
