# notify

What reaches a person about the work of others: the notification center,
preferences, do not disturb, appearing offline, the inbox
(`getInbox`), and what waits for a person's yes (`listProposals`). It owns the schema `notify`. Decision:
`docs/explanation/notifications.md`.

| Path | Holds |
|---|---|
| `*.go` | the root: `Kernel`, `Service`, shared types, the producer port (`request.go`), ports (`ports.go`, `delivery.go`), errors and events |
| `fanout/` | a producer's request becoming notifications: recipients, silencing, keywords; composes the one transaction spanning the parts |
| `inbox/` | the notification center, the inbox, retention, export and erasure |
| `preferences/` | level, keywords, do not disturb, conversation overrides, appearing offline |
| `availability/` | what others learn of a person's do not disturb |
| `waiting/` | `/proposals`: what waits for a person's yes, which the modules keep and notify lists and hands back to decide (below) |
| `postgres/` | `Store` on the schema `notify`; migrations, queries, `gen/` |
| `httpapi/` | the operations tagged `notifications` and `proposals` |
| `notifytest/` | in-memory fakes and the `Harness` the parts' tests run on |

Each part is a package on the `Kernel`; a part with tables has its own `Store`.

## Ports

- `Conversations` is answered by the chat service
  (`internal/app/cores/notify.go`); notify never reads the `chat`
  schema, and chat knows notify only by the request types.
- `Delivery` is the delivery module's: web push and the email digest.

## The producer port

A producer writes a `notify.Request` into the outbox in the transaction
of its change (topic `outbox.Notify`); the relay hands it to
`fanout.Service.Deliver`. A request reaches each recipient once
(`Request.ID`, or `DerivedID`). It carries identifiers and the
producer's fixed texts, never what a person wrote.

notify's own sources are `mention`, `direct`, `threadReply`,
`keyword` and `reaction`. Any other `notify.Source` is defined next to the producer's
code, and its request says what notify needs, so notify and the delivery
module name no producer:

- `Subject`: what it is about beyond a message; the producer ends it.
- `Line`: what its push says, in English, German and Spanish.
- `Asked`: the person asked for it, so neither mute nor a level of
  nothing holds it back.
- `Link`: the page its push opens when it is about no message.
- `Removed`: it tells the person of their own removal, so it reaches
  them though they may no longer read the conversation.

## Rules

- Only who may hear of it is told, checked at delivery and again before
  a push (`fanout.Service.Told`), always an enabled account, never an
  assistant or a service account.
- Whether a notification alerts is decided once, when it arrives, and
  stored as `silencedBy`. Do not disturb holds back alerts, never the
  unread count.
- A direct message and a thread reply keep no notification
  (`Source.Kept`): chat's read positions say what is unread.
- The reactions to a person's own message are one notification
  (`reaction`, request id `ReactionRequestID`), which fanout keeps in
  line with chat's reactions at delivery (`Conversations.Reactions`),
  under a lock on the request id so deliveries of one message take
  turns: a newer reaction replaces it by an unread one under a new id,
  so it comes first; one taken back names the latest who still counts;
  the last one taken back, or the author leaving, deletes it. Their own
  and, unless chosen, an assistant's never count. The choice `off` and
  muting the conversation delete the entries there are and make no
  news; the inbox reads them with a depth of their own and leaves out
  any the person may no longer see. Neither reading the conversation
  nor marking it read (`MarkAllRead` with a conversation or thread)
  reads it: only its id, or marking everything read, does, so one that
  came after the person's list
  stays. No badge counts it (`UnreadCount`,
  the inbox's `Reactions`), and it pushes only with the choice `push`.

## What waits for a person (`waiting/`)

`/proposals` is one collection over data notify does not own: each
module that keeps something for a person's yes implements
`waiting.Source` (defined in `waiting/`, where it is used) and offers it
in `module.Provides.Proposals`; `internal/app` hands notify the sources
of the modules that are on. notify merges their pages oldest first, cuts
a limited key's reach to its channels, and hands a decision to the
source that holds the proposal: the module keeps its data, scopes and
rules; `proposals:read` and `proposals:write` stand in for every
module's own scopes (`Source.Scopes`), and a key with a module's scope
reaches that module's kinds (`x-any-scopes`) (`acceptProposal`'s edits are validated against the kind's schema
there). A kind is open: a client ignores one it does not know, so a new
module adds one (a `workflow` later) without a break. A workflow's `ask`
is listed but not decided here (409): its message's buttons answer it.
Every source writes `proposals.changed` (`waiting.EventChanged`) with
the change: to the person who decides, or to the conversation where
everyone who posts does; the relay tells a small conversation's members
in person too (`realtime.Publisher`). `waiting` owns no table, so a
module switched off simply lists nothing.
