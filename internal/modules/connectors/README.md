# connectors

Connectors (docs/explanation/agent-tools.md, docs/explanation/connectors.md, `docs/adr/0018-feature-modules.md`):
remote MCP servers and outside A2A agents admins list in a catalog,
bound to the organization, a channel, a person or an assistant, and the
connections that sign in to them with OAuth or a credential entered
once. It owns the schema `connectors`.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (catalog, bindings, connections, sign-in, built-in connectors and their apps, tokens, personal data); `Runtime`, which serves a run; ports (`ports.go`), errors and events; `calls.go` and `callrun.go`: a workflow step's call of one tool |
| `internal/mcp/` | `connectors.Remote` on the MCP Go SDK |
| `internal/a2a/` | `connectors.Caller` for A2A agents |
| `internal/importing/` | `Importer`, which imports a server's skills in the work role |
| `internal/jobs/` | the skill import's jobs and the calls of remote servers |
| `internal/postgres/` | `Connectors`, the `Store` on the schema `connectors`; migrations, `rights.txt`, `rights-work.txt`, queries, `gen/` |
| `internal/httpapi/` | the operations of `api/modules/connectors.yaml` and `Personal` |
| `connectorstest/` | in-memory fakes |
| `wire/` | the service in the api and the runtime in the work role, both offered to the assistant module |

## Ports

- The assistant module provides its scopes and skills through the core
  (`Provides.Skills` and `Work.Skills`, read as `module.Core.Skills`
  through `Late`) and calls the runtime for its runs.
- The google module provides the built-in Google connector through the
  core (`Provides.Builtins`, read at each call as `module.Core.Builtins`);
  its catalog entry is that module's code, which this module writes once
  the api runs (`PutEntries`, the background task `connector-entries`).
- Every request goes through the egress `Connectors` client.
- `connector.removed` and `connector.installation_app_changed` go to the
  modules only (`identity.ServerTopic`), written in the change's
  transaction; the assistant module removes a connector's skills on the
  first, since a skill's source is no foreign key.

## Rules

- A workflow's call (`StartCall`) is made without a caller: the work role
  calls a remote server's tool, the api a built-in one's, once each. A tool
  that writes, or does not say that it only reads, settles as `asks` with a
  `CallQuestion`: its group, its real recipients, and whether only a
  person's yes to that very call counts (guarded: a guarded action, a
  destination data filled or nobody knows, any filled input of a writing
  remote tool). `AllowCall` takes that question's digest, and the call asks
  again when, right before it goes out, it would ask anything else. A
  call has a job per yes and one that is out (`running`) settles only by the
  job that sent it, by its person's erasure or, once that job must have been
  lost, as failed. Its
  input and answer go once the workflow has the answer or waits for it no
  more (`EndCall`, `EndCalls`), with their person's erasure, and else a day
  after the answer; the row stays 40 days, so no run makes the call again; the log names a failed call by id, tool and kind of failure.
- A run gets only the tools of servers bound to its scopes that its side
  is connected to; an assistant whose owner limited it gets no other
  server's.
- Sign-in is OAuth with PKCE, from a browser session only. A refusal is
  logged with the check that refused it, never a code, token or state.
- A remote server's tokens are sealed to the work role with the AI keys'
  public key, bound to the endpoints it sends them to, and only it
  opens and revokes them, never those a connection still keeps; a
  built-in connector's tokens, which the api uses, and app secrets are
  sealed under `SECRETS_KEK`. Tokens are refreshed under the
  connection's row lock, so a rotating refresh token is used once, and
  revoked when the connection goes unless another connection holds the grant
  (`Store.GrantHeld`).
- Removing or replacing the installation's app revokes and deletes the
  connections signed in with it; a sign-in that finishes meanwhile saves
  under the app's row lock, so it is deleted too or finds the app gone
  (`ErrAppGone`).
- `Personal` exports a person's connectors and connections, never a
  token, and erases them, revoking their tokens.
