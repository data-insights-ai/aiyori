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
| `*.go` | the rows (`Invocation`, `Grant`, `Handle`, `Policy`, `Consent`, `Switch`, `Notice`, `Envelope`) and their values; `Service`: `Admit` (depth, grant, caps), `Issue`, `Read`, `End`, `Close` and `MessageDepth`, `PersonalData`, `ErasePerson`, `ForgetAskersBefore`; the ports `Store`, `Holds`, `Owners`, `Members`, `Caps` |
| `internal/postgres/` | the schema `invocations` (`invocations`, `handles`, `policies`, `consents`, `switches`, `settings`, `notices`, `envelopes`), `Store`, and the api's rights |
| `internal/grants/` | `Grant`, `Reach` and `Admit`: whether an agent that is no member may answer, and what it reads (runtime, owner, switches, the channel's policy, every member's yes, the caps of who reads) |
| `internal/depth/` | a message's depth and an invocation's hops, refused past `chat.MaxAgentDepth` |
| `internal/handles/` | the read handle: `Issue` (a random token, stored by its hash, 15 minutes), `Check` (only with a live credential of its agent, never with `Aiyori-Owner-Access`, never past its end or the reply's close) and the events that end handles with their scopes |
| `internal/limits/` | the caps per asker and per conversation (`AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`, `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`) on the core's keyed limiters; deliveries to a member and integrations' firings are not capped |
| `internal/runtime/` | `Of`: an agent's runtime, derived from its account (hosted, external or none) |
| `internal/personal/` | `Part`: the export of every person column (fragment `api/modules/invocations.yaml`, `x-personal-data`), the erasure and the retention of the askers (`AGENT_INVOCATION_RETENTION`) |
| `invocationstest/` | the in-memory store, `Holds`, `Owners` and the `StoreContract` |
| `wire/` | `Module()`: the build on chat's holds and memberships and identity's owners of agents |

- A person column becomes the nil id (or its row goes) as ADR 0040's
  table says; erasure and the retention sweep take `chat.HoldsLock`
  shared, read chat's `HeldScope` in the same transaction and keep what
  a held conversation or a hold's custodian keeps. A yes kept for a hold
  is marked erased and is no yes.
- An owner's export holds their agents' invocations without other
  askers' ids, and names the conversation, message and reply only where
  the owner is a member (ADR 0040: an owner sees the log only where they
  read).
