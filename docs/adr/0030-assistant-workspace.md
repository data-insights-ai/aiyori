# 0030 Assistant workspace

## Context

Assistants should keep files between answers, run commands over them,
read web pages and search the web, on the sandbox (ADR 0010), the blob
store and the egress guard (ADR 0013) that exist.

## Decision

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
- **Legal hold** (ADR 0023). Expiry, retention and erasure skip a held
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
`web/<host>`, `web/.<domain>`, `web-search`. Once the answer is held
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
  call (ADR 0031); a rule on `run/internet` denies it.
- The model reads the exit code and the last 60000 characters.

### Web

- **`web_fetch`** uses the egress client `Web`: public https addresses
  only, checked after DNS on every connection and redirect, three
  redirects, 20 seconds, 5 MiB, 60000 characters of text. It asks first
  when the URL is not in the asking message (its root only when the
  message names the host) or when tainted (ADR 0031).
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

## Consequences

- Each active conversation can add `AI_WORKSPACE_MAX_MB` to the blob
  store until it expires.
- `run` copies the workspace in and out, which does not suit datasets.
- The sandbox image needs `sh`, `cp`, `tar` and `timeout`.
- Provider search costs its price on top of tokens.

## Alternatives

- **A volume per workspace**: `docker-proxy` refuses volumes (ADR 0010).
- **Files in PostgreSQL**: bytes belong in the encrypted blob store.
- **The work role writes the blob store**: it would need
  `STORAGE_ENCRYPTION_KEY`, which ADR 0013 keeps from it.
- **Provider search inside the answer's call**: outside rules,
  confirmations and audit.
- **Copying all attachments in**: a file would stay readable after a
  person's access ends.
