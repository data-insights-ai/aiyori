# integrations

Outside tools in the chat, a module (`docs/adr/0018-feature-modules.md`):
incoming webhooks post into a channel, with buttons and a form if they
like, and hear the answers at their action URL; outgoing webhooks send a
channel's messages to a URL and may answer; a service account's webhook
sends what reaches the account (a direct message, a mention, a reply in
a thread it follows) to its tool; slash commands call a URL from the
composer; a workflow hears its own webhook and calls URLs through it
(`docs/adr/0013-egress.md` for the way out). Since 0.5.0 incoming and
outgoing webhooks and slash commands are workflows (ADR 0037): no
operation creates or changes one here; the rows 0.4.9 left serve until
the upgrade copies them, and then as their workflows' endpoints.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service`, the module's core both parts build on (posting as an integration's account, issuing secrets, listing deliveries), the save-time check of a URL against identity's internal hosts (`hosts.go`, `CheckTarget`), the integrations and their deliveries (`integration.go`, `delivery.go`), bearer tokens (`bearer.go`), a person's erasure (`erasure.go`), an account's webhook as invocations derives its runtime from it (`invocations.go`, `WebhooksOf`, handed to invocations by `wire`); ports in `ports.go` (`Store`, `Chat`, `BodyReader`, `Accounts`, `Sender`, `Sealer`, `Fetcher`, `Hosts`, `Limiter`), `Audit` in `audit.go`, errors and events |
| `internal/webhooks/` | `Service` on the root: incoming webhooks (`incoming.go`: `VerifyToken`, `Receive`), outgoing ones (`outgoing.go`: `MessagePosted`), service accounts' webhooks (`accounts.go`: who sets them; `reached.go`: which messages reach an account and what its payload carries), the delivery worker that signs, sends and retries (`worker.go`: `Work`, `DeliverDue`, `Send`), the action URLs' answers to buttons and forms (`answers.go`), a workflow's calls (`calls.go`, guarded by `callguard.go` in the root: sealing and the internal hosts checked on each attempt) and the core events it hears (`hears.go`) |
| `internal/slashcommands/` | `Service` on the root and the webhooks' signed delivery: the menu and runs over the built-in commands, the registered ones and the other modules' (`commands.go`), and the registered commands 0.4.9 left (`slashcommands.go`), which are the module's `Provides.SlashCommands` too, so no other source takes their names (`module.SlashCommands.Names`) |
| `internal/postgres/` | `Store` on the schema `integrations`; migrations, sqlc queries, generated `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/integrations.yaml`, the endpoint of incoming webhooks and workflows' webhooks (`Endpoint`: `VerifyToken` or `VerifyWorkflowToken` in its `Verify`) and the part of a person's data |
| `wire/` | the module's composition root; `wiretest/` builds it on `integrationstest` |
| `integrationstest/` | in-memory fakes of `Store` and `Fetcher`, `Harness`, the module with both parts on the fakes for its tests, which stores webhooks and commands as 0.4.9 created them (`legacy.go`), and `RoundTrip`, which checks a payload against the contract (`egresstest.Sender` sends); tests take a real `chat.Service` on `chattest` |

- Every integration posts as its own service account, through chat's
  permission checks like anyone.
- A channel owner's webhook acts on its creator's access: it pauses
  (`paused_at`; `webhooks/paused.go`) when identity disables the creator
  or chat removes them from its channel (a round every 15 minutes,
  `PauseOrphaned`, pauses what those jobs missed; an enabled admin keeps
  access, as admins managed every channel's webhooks), and then neither
  delivers nor accepts posts; the channel's other owners are told
  (notify source `webhookPaused`), and its copy resumes it as the
  workflow does, which settles those notices (`copies.go`). A privileged webhook is the workspace's and never
  pauses.
- Only a privileged integration (one an admin set up, and every slash
  command) may call a host admins listed or mention a whole channel;
  every other URL is https to a public address.
- Secrets: an incoming webhook's token is stored as SHA-256; signing
  secrets are derived from `INTEGRATION_KEY` (`Core.SecretOf`), so the
  database holds none. Requests are signed with rho-kit's
  `crypto/signing`. A bearer token a receiver requires (`bearer.go`) is
  the receiver's, so it is sealed under `SECRETS_KEK` (`Sealer`,
  `Schema.Sealed`), bound to its integration and URL: a new URL needs it
  again, and one sealed for another URL is never sent. It is sent as
  `Authorization: Bearer` beside the signature, set by who may set the
  URL, and answered only as `bearerTokenSet`.
- Outgoing deliveries are a queue and a log (`integrations.deliveries`)
  worked by rho-kit's `batchworker`; a delivery may arrive twice, so
  receivers deduplicate by `X-Aiyori-Delivery`. Message text comes from
  `BodyReader`, so an encrypted channel sends nothing.
- An outgoing webhook and a slash command are triggers on their
  integration's account, a workflow's account, never asked as an agent
  (ADR 0040, step 3):
  each firing is an invocation of it (`Invocations.Fire`), with its
  asker, conversation and trigger, logged as its delivery is queued
  (`webhooks/outgoing.go`) or before its call (`slashcommands`) and
  closed as delivered or failed when that ends; a command's close is
  deferred, so a panic closes it too. Deleting the integration
  (`Service.Delete`) takes its queued deliveries and closes its open
  firings as agentUnreachable in the same transaction
  (`Invocations.Removed`). It sends today's payload,
  never an envelope, and is not capped; a message as deep in a chain of
  agents as `chat.MaxAgentDepth` fires nothing (its delivery is skipped,
  its invocation refused), nor does a command an agent calls that deep.
- A service account's webhook (kind `account`, no channel, one per
  account) is set by the owner of a person's account or by an admin for
  the workspace's, as its keys are; it posts nothing. Each new message
  is checked as the account, among the conversation's members
  (`Members`, chat's changes), again when it is sent; messages of
  service accounts and assistants reach none but the one agent a
  workflow's step asks with it (`Invocations.StepAsked`), and the text goes only
  while one of the account's keys reads the conversation
  (`Accounts.KeyReads`). Its events go to the owner's or the admins'
  topic (`AccountTopic`), never the conversation's. Each such delivery
  is an invocation (`webhooks/invoked.go`, `Invocations`): a member's
  is logged with trigger membership, uncapped (a step's under the call
  the step opened); an external agent that a
  message asked where it is no member gets its envelope
  (`accountInvoked`) instead, ids and a read handle with a new token
  each attempt, never text, once the agent is still enabled and the
  message still there (`stillAsked`). Removing the webhook closes the
  agent's open calls as agentUnreachable (`Invocations.Unreachable`). A delivery that ends for good closes its
  invocation; an envelope that never arrives as agentUnreachable.
- A workflow (ADR 0037) keeps two kinds of rows here, made when first
  needed (`workflows.go`): `workflow`, one per workflow with its webhook
  token's hash and its signing generation, and `endpoint`, one per URL it
  calls with that URL's bearer token. Both name the workflow
  (`workflow_id`), no channel or account; their `created_by` is the
  workflow's id, so no person's list or erasure shows them. The signing
  secret is derived from `INTEGRATION_KEY` with `WorkflowSalt(id,
  generation)`, stored nowhere. A post to `/hooks/workflows/{id}` keeps
  its body, sealed under `SECRETS_KEK` and bound to its row as a call's
  body and answer are, in `integrations.received` and emits `webhook.received`; the
  workflows module reads it and forgets it once its runs started
  (`ReceivedBody`, `ForgetReceived`; the worker drops what is older than
  the deliveries' log). A call (`Call`) is a delivery of its endpoint
  with the body built for it, checked against the internal hosts at
  sending as at save, signed and retried as every delivery; its answer
  (at most 64 KiB) is kept on the delivery, and `call.settled` tells the
  workflows module when it ended. Deleting the workflow takes its rows
  (`RemoveWorkflow`).
- An incoming or outgoing webhook the upgrade to 0.5.0 copied into a
  workflow (ADR 0037, `copies.go`) keeps its row, marked `copied_at`, and
  that row is the workflow's endpoint: its URL, token hash and salt, so
  its old URL, token and signing secret stay. The workflow's id is the
  row's. From then on only the workflow fires it: a
  message triggers it no more, and its legacy route posts through the
  workflow in the request (`PostCopied`): the workflow's leading post of
  the webhook's message runs before the response, with the thread, the
  files, the display name and the mentions checked as before, and the
  route answers 201 with the message, as 0.4.9 did; once its workflow is
  edited so it no longer posts that message first, it answers 409. Rotating its token or secret writes the row, and
  the workflows module sets it as its workflow is (`SetCopySource`:
  active, paused or gone), so the release before, after a rollback, fires nothing the
  workflow no longer would.
- A registered slash command the upgrade copied keeps its row the same
  way: it leaves the menu's registered commands, and its workflow (a workspace workflow
  whose command works everywhere) calls its URL with today's payload and
  signature in the request (`CallNow`, logged as a delivery of the row)
  and answers as before. Each call is an invocation of the workflow's
  account (`FireCommand`, `CommandDelivered`), limited in hops as the
  registered command's was. A workflow that stops turns the row into
  its `endpoint` (`RetireCopiedCommand`), as the release before ignores
  a paused command, so after a rollback it runs no more. Enabling the
  workflow again unchanged (no version a person wrote) makes it a command
  again with the visibility it was copied with (`copied_visibility`); a changed
  workflow leaves it retired. The copy marks a source copied only as it
  read it (`MarkCopiedAsRead`), in the transaction that stores its
  workflow.
- Every change is audited with ids only, never a URL or secret.
- It needs the module `invocations` (ADR 0040), which logs and admits
  every call of an agent; an external agent is invoked without
  membership only through it.
