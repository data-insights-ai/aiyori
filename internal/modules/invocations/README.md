# invocations

The one log of every call of an agent, hosted, external or none, and
what an agent may read where it is no member (ADR 0040): invocations,
read handles, conversations' policies, yeses and switches, the
workspace's switch for mention without membership, notices and the
owners' envelope opt-ins. A feature module (ADR 0018) that cannot be
switched off (`AlwaysOn`): every agent call needs its log, grant and
consent.

| Path | Holds |
|---|---|
| `*.go` | the rows (`Invocation`, `Grant`, `Handle`, `Policy`, `Consent`, `Switch`, `Notice`, `Envelope`, `Rules`) and their values; `Service`: `Admit` (depth, grant, caps; a member uncapped), `Describe` (an agent's runtime, owner and host, `agents.go`), `ServiceRuntimes` (the same runtime for identity's users, the core port `Runtimes`, with one read of the accounts, the webhooks and the opt-ins for a whole list), `Issue`, `Read`, `End` (ends the handles an event scopes and closes their calls, as agentUnreachable when the agent can no longer be reached, else stopped), the events that call it (`ends.go`: `AccountDisabled`, `MemberLeft`, `MessageChanged`, `KeysChanged`; `ErasePerson` ends the asker's first), `Close`, `CloseReply`, `Spent` (a hosted run's cost), the webhooks' side (`envelopes.go`: `Reached` logs a member's delivery; `fire.go`: `Fire` logs an outgoing webhook's firing or a slash command's call as an invocation of the integration's account, runtime none, read as a member, limited in hops and uncapped, never an envelope, `TooDeep` says beforehand which message it refuses, and `Removed` closes an integration's open firings as agentUnreachable in the transaction that deletes it; `ExternalOf` and `Hand` give an envelope a new token per attempt of the handle the call got as it opened, `Delivered` closes; `Unreachable` closes an agent's calls when its runtime turns none, and `Sweep`, a round each minute, ends every handle while integrations is off and fails as timedOut each call whose handle ended or expired) and `MessageDepth`, `PersonalData`, `ErasePerson`, `ForgetAskersBefore`, `ForgetErased`; the ports `Store`, `Holds`, `Owners`, `Members`, `People`, `Agents`, `Webhooks` (integrations', handed over late by `UseWebhooks`), `Caps`; `Chat` (`chatport.go`), chat's port `chat.Invocations` |
| `conversations.go`, `log.go`, `notices.go`, `optin.go` | the operations (tag `agent`): the workspace's switch (an admin's), a conversation's switch (a channel's owners and admins, a direct conversation's people), a channel's grant per agent, a person's yes and its withdrawal, each ending the handles it takes away; each is decided by people only, never by a service account, whatever its role or membership (`person`); the admins' log and the owner's (other askers and the ids of conversations the owner is not in left out); the notice of an external agent's host; the owner's opt-in (a browser session) and opt-out (which calls `Unreachable`), each telling the directory `agent_runtime.changed` in its transaction, as integrations does for a webhook added or removed; the port `Channels` (chat's) |
| `internal/roster/` | the list of every agent (`listAgents`, `getAgent`): what `listAssistants` (the assistant module's, handed over late by `UseAssistants`, none while it is switched off), `listMyServiceAccounts` and, for an admin, `listUsers` with kind service show the caller, each asked with the scope of its own operation, so it shows nobody an agent they hide; with each agent's runtime, addressing, default grant (`grants.Default`) and whether the caller reads its log. A page ends in either part behind a cursor sealed to the caller (`cursor.go`); an admin's service accounts are read a page of identity's list at a time. `getAgent` asks the agent's own source by id (`getAssistant`, identity's `people.User` or one's own accounts) |
| `internal/httpapi/` | the handlers of the fragment `api/modules/invocations.yaml` |
| `internal/postgres/` | the schema `invocations` (`invocations`, `handles`, `policies`, `consents`, `switches`, `settings`, `notices`, `envelopes`), `Store`, and the api's and the work role's rights |
| `internal/grants/` | `Grant`, `Reach` and `Admit`: whether an agent that is no member may answer, and what it reads (runtime, owner, switches, the channel's policy, every member's yes, the caps of who reads) |
| `internal/depth/` | a message's depth and an invocation's hops, refused past `chat.MaxAgentDepth` |
| `internal/handles/` | the read handle: `Issue` (a random token, stored by its hash, 15 minutes), `Check` (only with a live credential of its agent, never with `Aiyori-Owner-Access`, never past its end or the reply's close) and the events that end handles with their scopes |
| `internal/limits/` | the caps per asker and per conversation (`AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`, `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`) on the core's keyed limiters, counted in the api and the work role alike (a wake), whose Redis login reaches exactly their keys; deliveries to a member and integrations' firings are not capped |
| `internal/runtime/` | `Of`: an agent's runtime, derived from its account (hosted, external or none) |
| `internal/personal/` | `Part`: the export of every person column (fragment `api/modules/invocations.yaml`, `x-personal-data`), the erasure, the retention of the askers (`AGENT_INVOCATION_RETENTION`) and, once a hold is released, what it kept of erased people (`ForgetErased`) |
| `invocationstest/` | the in-memory store, `Holds`, `Owners`, `Members`, `People`, `Agents`, `Webhooks`, `Erasures`, the `StoreContract` and the work role's `WorkContract` |
| `wire/` | `Module()`: hears identity's `account.disabled` and `api_keys.changed` and chat's `member.removed`, `message.edited` and `message.deleted`, which end handles (`hears.go`), and ends every external handle as soon as integrations is switched off; the build on chat's holds and memberships and identity's people, service accounts, owners of agents and erased accounts; `chat.Invocations` in the api and the work role, and the service as both roles' offer (integrations' webhooks, the assistant's costs) |

- A person column becomes the nil id (or its row goes) as ADR 0040's
  table says; erasure and the retention sweep take `chat.HoldsLock`
  shared, read chat's `HeldScope` in the same transaction and keep what
  a held conversation or a hold's custodian keeps. A yes kept for a hold
  is marked erased and is no yes. Once the hold is released, the
  retention sweep forgets what it kept of erased accounts
  (`identity.ErasedSweep`, as assistant runs and memory); without
  identity's records it fails.
- An owner's export holds their agents' invocations without other
  askers' ids, and names the conversation, message and reply only where
  the owner is a member (ADR 0040: an owner sees the log only where they
  read).
- Chat asks `Chat.Invoke` about every agent a message or a wake asks, in
  that transaction: a member is logged and answers as before; one that
  is no member only as `Admit` says, a hosted assistant in a direct
  conversation of people as today (the conversation), in a channel
  behind the workspace's and the conversation's switches with the
  thread; never beyond what chat says the asker reads
  (`chat.Invoke.AskerReads`, ids when it says nothing). A module switched off or a chain past `chat.MaxAgentDepth`
  closes the reply as `agentUnreachable`, a cap as `rateLimited`; every
  other refusal (switches, guest, encrypted, policy) does not ask the
  agent, as a mention of one that is no member did before. Chat reads an
  external invocation (`Chat.Open`) only while the call presents its live
  read handle (`Aiyori-Invocation`, `Presented`) with the agent's own key
  or grant, never beside `Aiyori-Owner-Access`; the agent answers by
  posting its reply under the reply's id, text only, which closes it. A mention
  of an agent of runtime `none` that is no member is no call and is not
  logged; its triggers are (`Fire`). Closing an answer closes its
  invocation (`CloseReply`) and ends its handle.
- An external agent's runtime is derived from its account (identity: a
  workflow's keyless account is none), its webhook and whether it is an
  integration's (integrations, `Webhooks`) and its owner's opt-in to
  `EnvelopeVersion` (`envelopes`); without integrations every service
  account is `none`. Without membership the grant never reaches beyond
  what a guest reads (the conversation, no documents) where a guest is a
  member, among the members chat read
  in the message's transaction (`chat.Invoke.Members`); a person's external agent
  is asked only where its owner is a member; in a direct or group
  conversation it reads more than the message only with every person's
  yes there (an erased member's kept yes is none).
- A hosted run adds its cost to its invocation (`Spent`), in the work
  role.
