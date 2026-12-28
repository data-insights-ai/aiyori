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
| `*.go` | the facade `Service`, which builds the parts below and hands each only its own port of the one `Store` (`service.go`), and delegates every operation to its part, one file per part; the rows and values re-exported from the parts (`Invocation`, `Grant`, `Handle`, `Policy`, `Consent`, `Switch`, `Notice`, `Envelope`, `Rules`, `Ask`, `Admission`, `Personal`); every error of the module, named once (`errors.go`), and its events (`events.go`, and in `ends.go` the core events that end handles: `AccountDisabled`, `MemberLeft`, `MessageChanged`, `KeysChanged`); the ports (`ports.go`): `Store`, the whole schema as one adapter implements it and nothing but the sum of the parts' ports, `Holds`, `Owners`, `Members`, `People`, `Accounts`, `Agents`, `Webhooks` (integrations', bound late through `module.Core.Webhooks`), `Caps` |
| `internal/admission/` | `Admit` (depth, grant, caps; a member uncapped), `MessageDepth`, and `Chat`, chat's port `chat.Invocations` (`chat.go`): it reads an outside agent's rules behind their shared lock, logs every call in the asking message's transaction, issues an external call's handle, reads by the handle presented and closes a call with its answer; its port `Store`, `People` and `Handles` |
| `internal/personaldata/` | what the module keeps of one person: `PersonalData` for the export, `ErasePerson` (the asker's handles end first), `ForgetAskersBefore` and `ForgetErased`, each under the holds' lock; its port `Store`, `Holds` and `Owners` |
| `internal/refusals/` | the refusals every part shares: `ErrNotFound`, `ErrForbidden`, `ErrInvalidInput`, `ErrConflict` |
| `internal/calllog/` | `Invocation` with its triggers and outcomes; the admins' log and the owner's (`AdminLog`, `OwnerLog`, `AsOwnerSees`: other askers and the ids of conversations the owner is not in left out); `Spent`, a hosted run's cost added to its call; its port `Store` |
| `internal/rules/` | the operations (tag `agent`): the workspace's switch (an admin's), a conversation's switch (a channel's owners and admins, a direct conversation's people), a channel's grant per agent, a person's yes and its withdrawal (`conversations.go`), each taking access away as a revocation (`Revoking`); each is decided by people only, never by a service account, whatever its role or membership (`person`); its port `Store` and the ports `Channels` (chat's), `People`, `Accounts`, `Members`, `Lines` |
| `internal/revoke/` | `Revoking`: a change that takes access away, the end of the handles it gave and the close of their calls (agentUnreachable when the agent can no longer be reached, else stopped), in one transaction behind the rules' advisory locks (`RuleLock`); `Revoke` without a change, for the events; its port `Store` (`LockRules`, `EndHandles`, `CloseOpenExternal`) |
| `internal/optins/` | the owner's opt-in to the envelope with who may ask the agent (a browser session; narrowing to the owner a revocation) and opt-out, each telling the directory `agent_runtime.changed` in its transaction, as integrations does for a webhook added or removed; the opt-out a revocation; its port `Store` and `Agents` |
| `internal/notices/` | the notice of an external agent's host: due on first use and after the host changed; its port `Store` |
| `internal/envelopes/` | the webhooks' side: `Reached` logs a member's delivery; `Fire` logs an outgoing webhook's firing or a slash command's call as an invocation of the integration's account, runtime none, read as a member, limited in hops and uncapped, never an envelope, `TooDeep` says beforehand which message it refuses, and `Removed` closes an integration's open firings as agentUnreachable in the transaction that deletes it (`fire.go`); `ExternalOf` and `Hand` give an envelope a new token per attempt of the handle the call got as it opened, `Delivered` closes, but for a delivery a workflow's step waits on; `Unreachable` closes an agent's calls when its runtime turns none, and `Sweep`, a round each minute, ends every handle while integrations is off and fails as timedOut each call whose handle ended or expired; its port `Store` and `Kinds` |
| `internal/stepcalls/` | the calls a workflow's agent step makes of an agent that runs outside: trigger `workflow` with the message that asked, open while the step waits, for a member too. `Of` and `Asked` read one (the step, the member's webhook), `AnsweredBy` finds the call a posted message answers, `Taken` says where another question could take the answer, which admission asks behind the agent's lock, `Answer` closes one, `End` any when nothing waits, `Lapse` (in the minute's `Sweep`) those whose run went away; its port `Store` |
| `internal/roster/` | the list of every agent (`listAgents`, `getAgent`): the hosted agents the assistant module shows the caller (bound late through `module.Core.Agents`, none while it is switched off), their own service accounts and, for an admin, identity's service accounts, each asked with the scope its former operation needed (`assistant:read`, `identity:read`), so it shows nobody an agent they hide; with each agent's runtime (hosted or external, a workflow's and a system account left out), whether an external one is askable, its webhook's host, addressing, default grant (`grants.Default`) and whether the caller reads its log; `Hosted` and `External` build one row. A page ends in either part behind a cursor sealed to the caller (`cursor.go`); an admin's service accounts are read a page of identity's list at a time. `getAgent` asks the agent's own source by id (the assistant module, identity's `people.User` or one's own accounts) |
| `internal/httpapi/` | the handlers of the fragment `api/modules/invocations.yaml`; an envelope operation on a hosted agent its manager sees answers `wrongRuntime` |
| `internal/httpapi/agents/` | the agent as one thing (ADR 0040): `createAgent`, `getAgent` with a hosted agent's settings, `updateAgent`, `disableAgent`, `enableAgent`, `getAgentCapabilities`; each step the operation it replaced, the assistant module's for a hosted agent (`module.Core.Agents`) and identity's service accounts and accounts for an external one, called with that operation's scope; its ports `Roster`, `Accounts`, `Users`, `Grants` |
| `internal/postgres/` | the schema `invocations` (`invocations`, `handles`, `policies`, `consents`, `switches`, `settings`, `notices`, `envelopes`), `Store`, and the api's and the work role's rights |
| `internal/grants/` | `Grant`, `Reach` and `Admit`: whether an agent that is no member may answer, and what it reads (runtime, owner, switches, the channel's policy, every member's yes, the caps of who reads) |
| `internal/depth/` | a message's depth and an invocation's hops, refused past `chat.MaxAgentDepth` |
| `internal/handles/` | the read handle: `Issue` (a random token, stored by its hash, 15 minutes, or until a workflow's step stops waiting, `StepLifetime` at most), `Check` (only with a live credential of its agent, never with `Aiyori-Owner-Access`, never past its end or the reply's close) and the events that end handles with their scopes; `Service` with its port `Store`: `Issue`, `Read`, `Presented` (the caller's live handle), `Close`, `CloseReply` |
| `internal/limits/` | the caps per asker and per conversation (`AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`, `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`) on the core's keyed limiters, counted in the api and the work role alike (a wake), whose Redis login reaches exactly their keys; deliveries to a member and integrations' firings are not capped |
| `internal/runtime/` | `Of`: an agent's runtime, derived from its account (hosted, external or none); `Party`: what an account is to the API (agent, workflow, system); `Describer` (`describe.go`): `Describe`, an agent's runtime, owner and host, and `DescribeServices`, what identity's service accounts are (the core port `Runtimes`: an external agent, askable or not, a workflow's or a system account), with one read of the accounts, the webhooks, the opt-ins and the meeting feeds' accounts (`Systems`) for a whole list; `Agent`, a service account with its owner; `Envelope` and `EnvelopeVersion`, the owner's opt-in it is derived from, and `Askers`, who it lets ask the agent; `Nobody`, the owner of the organization's agents and what an erased person leaves behind |
| `internal/personal/` | `Part`, the adapter of `personaldata`: the export of every person column (fragment `api/modules/invocations.yaml`, `x-personal-data`), the erasure, the retention of the askers (`AGENT_INVOCATION_RETENTION`) and, once a hold is released, what it kept of erased people (`ForgetErased`) |
| `invocationstest/` | the in-memory store, `Seeded` (a store that also writes rows as they are, for the contract), `Holds`, `Owners`, `Members`, `People`, `Agents`, `Webhooks`, `Erasures`, the `StoreContract` and the work role's `WorkContract` |
| `wire/` | `Module()`: hears identity's `account.disabled` and `api_keys.changed` and chat's `member.removed`, `message.edited` and `message.deleted`, which end handles (`hears.go`), and ends every external handle as soon as integrations is switched off; the build on chat's holds and memberships and identity's people, service accounts, owners of agents and erased accounts; `chat.Invocations` in the api and the work role, the service as both roles' offer (integrations' deliveries, the assistant's costs); integrations' webhooks (`module.Core.Webhooks`, in the api) and the assistant module's assistants (`module.Core.Agents`) come through the core, bound late |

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
  of an account that is not asked where it is no member (an external
  agent that is not askable, a workflow's or a system account; the log
  stores runtime `none` for it) is no call and is not logged; a
  workflow's triggers are (`Fire`). Closing an answer closes its
  invocation (`CloseReply`) and ends its handle.
- What a service account is is derived from it (identity: a workflow's
  keyless account), its webhook and whether it is an integration's
  (integrations, `Webhooks`), a meeting feed's (meetings, `Systems`) or a
  provisioning connection's, and an external agent is askable with its
  owner's opt-in to `EnvelopeVersion` (`optins`); without integrations
  none is askable. Without membership the grant never reaches beyond
  what a guest reads (the conversation, no documents) where a guest is a
  member, among the members chat read
  in the message's transaction (`chat.Invoke.Members`); a person's external agent
  is asked only where its owner is a member, and only by its owner
  unless the owner chose members (`Askers`); in a direct or group
  conversation it reads more than the message only with every person's
  yes there (an erased member's kept yes is none).
- A hosted run adds its cost to its invocation (`Spent`), in the work
  role.
