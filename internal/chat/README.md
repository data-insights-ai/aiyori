# chat

Conversations: public and private channels, direct conversations of 2 to
8 people, notes to self, their members, Markdown messages with their
history, threads, reactions, buttons and forms, read positions, files,
pins and saved messages, status and sidebar, presence and typing, search,
link previews, and assistants' answers. It owns the schema `chat`. Why
message text is kept apart: `docs/adr/0006-end-to-end-encryption.md`.

| Path | Holds |
|---|---|
| `*.go` | the kernel (`Service`, `Kernel`), shared types, errors, read helpers (`reads.go`), the ports (`ports.go`), who may post where (`postable.go`), end-to-end encryption's checks (`encryption.go`) |
| `rich/` | what a message carries besides Markdown: A2UI components and cards; imports nothing of chat |
| `messages/` | posting, editing, deleting, quoting; composes the one transaction of a post |
| `mentions/` | the mention tokens, whom they reach, the text helpers |
| `notices/` | what chat asks notify to tell, in the change's transaction |
| `postgres/` | `Store` on the schema `chat`, with `postgres/search` and `postgres/records`; migrations, queries, `gen/` |
| `files/` | uploads, downloads, thumbnails, a channel's files, the purge, the queue of malware scans, the check of files stored without one, and its port `Scanner` (scanning module) |
| `records/` | retention, a person's export and erasure, what legal holds keep (`held.go`) |
| `statistics/` | the workspace statistics for admins |
| `organizing/` | pins and saved messages |
| `sidebar/` | a person's sidebar and its sections |
| `reading/` | read positions, unread, followed threads |
| `relayed/` | a shared channel's relayed copies, for the shares module |
| `answers/` | which assistants a message asks, and writing their answers |
| `observing/` | a channel observer's pauses |
| `history/` | a conversation's messages by page, and a message's versions |
| `changes/` | what changed since a position (ADR 0032) and the outbox headers that say who is told |
| `grouplinks/` | linked groups (ADR 0014) |
| `channels/` | a conversation's life: creating, settings, members, default channels, the lists |
| `forms/` | answering a message's buttons and forms |
| `wake/` | waking an assistant without a person's new message |
| `importing/` | an import's channels, members, messages and files |
| `presence/` | presence, typing and statuses |
| `reactions/` | emoji reactions |
| `acknowledging/` | acknowledging a message that asks for it |
| `search/` | the search by words and the workspace search |
| `redis/` | `presence.Live` and the replicas' presence states |
| `parts/` | `Parts`, the services the modules call |
| `httpapi/` | the operations tagged `chat` |
| `chattest/` | in-memory fakes and `Stack`, the core the parts' tests build on; `contract/` holds what a fake and the postgres store both pass |

Each part is a package on the kernel; a part with tables has its own `Store`.

## Ports

- Out: `Store`, `Accounts` (the identity service; chat never reads the
  `identity` schema), `BlobStore`, `Workspace`, `Audit`.
- Core ports that modules fill: `Groups`, `Previews`, `EmojiNames`,
  `Holds`, `EncryptionPolicy`, `Epochs`, `AnswerQueue` (assistant).
  Without the module the port knows nothing, and an answer is refused.
- In: the modules call `Parts`; they read message text only through
  `Service.Bodies`.

## Rules

- **Access.** Every operation on a channel, its members, messages,
  threads and files passes `accessTo` (`service.go`), which also holds a
  key limited to channels to them. A channel the caller may not read
  answers `ErrNotFound`. Channel names are one namespace: a name a
  private channel has answers "taken", which shows the name exists and
  nothing else. Being admin is no way into a private conversation.
- **One transaction per change.** A part changes the store and adds its
  events inside `Kernel.InTx`; `Events.flush` writes them to the outbox
  in the same transaction, and the relay publishes after the commit.
  Steps of the posting transaction (in `mentions`, `notices`, `reading`,
  `files`, `forms`, `answers`) take the transaction and open none.
  Typing and presence skip the outbox (ADR 0007). The whole path:
  `docs/explanation/code-tour.md`.
- **Message text.** Every reader goes through `bodies` (API) or
  `Service.Bodies` (modules); both stay inside one channel and give
  nothing for an end-to-end encrypted one (ADR 0006).
- **Order and unread go by id.** Message ids are UUIDv7, made before the
  commit. A post may bring its own id (`NewMessage.ID`) and is then
  idempotent on it.
- **Mentions** are tokens in the Markdown, counted only where CommonMark
  reads them as text; `mentions/testdata/mention-tokens.json` holds the
  cases the web app runs too.
- **Assistants.** A message that names an assistant member opens its
  answer and enqueues an `AnswerJob` in the message's transaction. The
  assistant alone writes its open answer.
- What notify is asked to tell: `notices/` and `internal/notify/README.md`.
