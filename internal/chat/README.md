# chat

Conversations: public and private channels, direct conversations of 2 to
8 people, notes to self, their members, Markdown messages with their
history, threads, reactions, buttons and forms, read positions, files,
pins and saved messages, status and sidebar, presence and typing, search,
link previews, and assistants' answers. It owns the schema `chat`. Why
message text is kept apart: `docs/adr/0006-end-to-end-encryption.md`.

| Path | Holds |
|---|---|
| `*.go` | the kernel (`Service`, `Kernel`), shared types, errors, read helpers (`reads.go`), the ports (`ports.go`), what is posted and who may post where (`postable.go`), end-to-end encryption's checks (`encryption.go`) |
| `rich/` | what a message carries besides Markdown: A2UI components and cards; imports nothing of chat |
| `wakes/` | why an assistant answers without a message that asked it (`Wake`), which an answer's job carries; imports nothing of chat |
| `messages/` | posting, editing, deleting, quoting; composes the one transaction of a post |
| `markdown/` | a message's Markdown read as the web app renders it, which mentions, previews and the record's foreign-input check parse with |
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
| `stepask/` | the text with which a workflow's step asks an agent that runs outside: the instruction, and its values as a block no value can leave; read apart again for the agent's webhook |
| `answers/` | which assistants a message asks, and writing their answers |
| `observing/` | a channel observer's pauses |
| `history/` | a conversation's messages by page, and a message's versions |
| `changes/` | what changed since a position (ADR 0032) and the outbox headers that say who is told |
| `grouplinks/` | linked groups (docs/explanation/user-groups.md) |
| `labels/` | channel labels: the admins' set, and the labels a channel's owners put on it (ADR 0037); `Places` and `PlaceLabels` for the workflows engine alone, which check no caller and stay out of the HTTP adapter |
| `channels/` | a conversation's life: creating, settings, members, default channels, the lists |
| `forms/` | answering a message's buttons and forms, a poll's vote among them |
| `polls/` | polls (docs/explanation/documents-and-polls.md): a sealed poll of an end-to-end encrypted channel (`sealed.go`: modes and closesAt in clear, one ballot per member as ciphertext, replaced only where changeable, none once closed; `ballots.go`: its anonymous ballots, one blind-signed token per member and a ballot of nobody, docs/reference/anonymous-ballots.md, with `blind/` for the signatures), the form derived from a poll, an anonymous poll's votes kept under keys that name no voter until closing derives the voters and seals it, its closing and the api's poll round, which closes polls at their time and reminds once, a poll's outcome for the modules that hear `poll.closed` (`Outcome`, no caller), and its two guards: only people vote (`Voter`, at the vote, so no ballot needs to say who voted) and a question with votes is not edited (`Unvoted`) |
| `wake/` | waking an assistant without a person's new message |
| `importing/` | an import's channels, members, messages and files |
| `presence/` | presence, typing and statuses |
| `reactions/` | emoji reactions |
| `acknowledging/` | acknowledging a message that asks for it |
| `search/` | the search by words and the workspace search, both also over the texts modules keep outside messages (`Texts`) |
| `redis/` | `presence.Live` and the replicas' presence states |
| `parts/` | `Parts`, the services the modules call |
| `httpapi/` | the operations tagged `chat` |
| `chattest/` | in-memory fakes and `Stack`, the core the parts' tests build on; `contract/` holds what a fake and the postgres store both pass; `assistants/` is chat with assistants that answer (`AssistantAccounts`, `NewAnswers`) |

Each part is a package on the kernel; a part with tables has its own `Store`.

## Ports

- Out: `Store`, `Accounts` (the identity service; chat never reads the
  `identity` schema), `BlobStore`, `Workspace`, `Audit`.
- Core ports that modules fill: `Groups`, `Previews`, `EmojiNames`,
  `Holds`, `EncryptionPolicy`, `Epochs`, `AnswerQueue` (assistant),
  `Invocations` (invocations, `invocations.go`). Without the module the
  port knows nothing, and an answer is refused; without `Invocations`
  (`NoInvocations`) no agent that is no member is asked or reads.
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
- **Order and unread go by id.** Message ids are UUIDv7, made in the
  post's transaction once it holds its member and thread, so a post that
  waited for them stands above what was posted meanwhile. The limit: the
  conversation's head, which orders the commits, is locked only at the
  transaction's end, so of two posts at the same moment the one with the
  lower id can commit last, and who read the other in between does not
  see it as unread. Making the id under the head's lock would have every
  post in the channel wait for the whole of the one before. A post may
  bring its own id (`NewMessage.ID`), made earlier still, and is then
  idempotent on it; `MessageIDAt` derives one from a time and a key, for
  a job that may run again.
- **Mentions** are tokens in the Markdown, counted only where CommonMark
  reads them as text; `mentions/testdata/mention-tokens.json` holds the
  cases the web app runs too.
- **Assistants and other agents.** A message that names an agent asks
  `Invocations.Invoke` in its transaction for each (ADR 0040): a member
  answers as before, one that is no member only where the module admits
  it. An admitted assistant gets its answer and `AnswerJob`; a refused
  agent a reply closed at once with the problem, the message posting all
  the same; an admitted external agent no reply chat opens. A workflow's step asks
  one with `NewMessage.Asks` (`answers/step.go`), for the step's asker and
  until its deadline; not allowed, or where another question could take the answer, nothing is
  posted (`ErrAgentNotAsked`, `ErrAgentBusy`). An agent names the call it answers by
  its reply id (`NewMessage.ReplyID`): where it is no member that is the
  message's id, a member's message closes the call as its answer. Closing an
  answer closes its invocation. The assistant alone writes its open
  answer. The reply of an agent that is no member keeps the grant it was
  admitted with (`Message.ReadGrant`, stored as the reply is), which
  every reader gets ("read: …").
- **Agents that are no member** read and write only by their open
  invocations (`Access.Invocations`), never by an open answer: a
  conversation grant reads as a member (`CanRead`), a narrower one only
  single messages and the lists of `history` (`Access.Reads`,
  `Kernel.ReadMessage`, `Kernel.ReadAccess`), each up to the message
  that asked, and writes only its reply (`Access.Writes`); an external
  agent posts its answer under the reply's id, text only, in the
  thread that asked (`messages/invoked.go`, checked again in the
  transaction by `Kernel.StillInvoked`), which closes the invocation; a grant that
  reads a message at least also knows the channel and its members
  (`Channel`, `Members`). The grant never reaches beyond what the asker
  reads (`Invoke.AskerReads`): a member's browser session the
  conversation, an API key without chat read ids only, a wake no person
  is behind nothing, as it is asked by no member. A message an
  agent posts is at least one deep (`Kernel.AgentDepth`).
- What notify is asked to tell: `notices/` and `internal/notify/README.md`.
