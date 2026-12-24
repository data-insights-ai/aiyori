# documents

The documents of a conversation, which several people write at once
([Record, documents and polls](../../../docs/explanation/documents-and-polls.md),
"Documents" and "Writing together"; ADR 0038). Each has a message of its
own, whose thread is where people talk about it.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with creating, reading, renaming and deleting, the commits (`commits.go`: `Send`, `Commits`), the versions kept, their restore and the mentions a version adds (`versions.go`), the comments (`comments.go`), the sealed documents of encrypted conversations (`sealed.go`), who is where in a document (`carets.go`), the policy (`policy.go`), the kinds of live block (`liveblocks.go`), a person's data (`personal.go`), ports in `ports.go` (`Store`, `Chat`, `Limiter`, `Accounts`, `Audit`), errors and events |
| `internal/engine/` | a document's text: applies a commit's steps, moves them over the commits since, checks them against `schema.json` (the web editor's), moves a comment's range over them and writes Markdown; knows no person and no store |
| `internal/postgres/` | `Store` on the schema `documents`; migrations, the api login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/documents.yaml` (tag `channel-documents`; `documents` is a person's own Google files) and the module's personal data (`Personal`: `documents`, `documentChanges`, `StageData`) |
| `documentstest/` | an in-memory fake of `Store`, the contract every store holds (`StoreContract`) and `Harness`, the service on the real chat service |
| `wire/` | the module's composition root, with the operator's ceilings (`DOCUMENTS_MAX_*`); `wire/wiretest` builds it on `documentstest` |

- The server orders the commits. One is worked out before the
  transaction, which stores it only if no other came first; otherwise it
  is worked out again, five times at most, then the client catches up
  (`document-behind`).
- A commit carries its sender's own `ref`, so one sent twice counts once.
- Who reads the conversation reads its documents, who may post there
  writes them. An invited agent reads a document only by a grant that
  takes in documents and reaches its message (`chat.DocumentChannel`).
- Chat refuses to delete a live document's message (`chat.Attached`,
  which the service implements); deleting the document takes it along.
- Every change sends `document.changed` with identifiers, the version and
  what changed to the conversation's topic; a client fetches the commits
  after its own. `document.caret` goes the way typing does
  (`presence.Tell`): at once, not stored, once a second at most.
- `SaveVersions`, a round of the module, keeps the whole text once edits
  pause for two minutes and after 200 commits or 2 MiB of steps; a restore
  keeps the text it replaces.
  With a version go the mentions written since the last one, each in the
  name of who wrote it (`messages.MentionWithin`).
- A comment is a reply in the document's thread with a range. Its range is
  stored at the version it was moved to last: each kept version moves all
  of them, a read moves them over the few commits since.
- Erasing a person drops their name from documents, commits and versions; the text
  stays, as a channel's messages do.

## Sealed documents

In an end-to-end encrypted conversation the members' devices write and
check the document
([Documents, sealed](../../../docs/explanation/documents-and-polls.md));
the server orders and bounds what they seal, and reads none of it.

- A sealed document is a row like the others, titled "encrypted" and
  without a text; its entries (commit, snapshot, settling) are its
  versions, its objections stand beside a snapshot. `Sealing` is what the
  server knows of it.
- `SendSealed` takes an entry on the newest version alone and in the
  group's current epoch (`chat.Seal`), and no commit while members hold
  different texts (`document-unsettled`). The other write operations refuse
  a sealed document, and agents seal nothing.
- Its versions are the snapshots. `MarkDue` asks the devices for another
  half a retention period after the last; `Store.PruneSealed` deletes what
  a later snapshot covers.
- The web app's side is `web/src/features/documents/sealed/` (a device's
  checks) and `web/src/features/documents/encrypted/` (what the page has
  open).

## Live blocks

A document shows a module's data by a node `liveBlock` with two
attributes, `kind` and `params`, and holds none of the data. `documents`
knows no kind: the module that owns the data brings one, on both sides,
without a change here.

- **Server**: a `module.LiveBlock` in `Provides.LiveBlocks`: the kind
  (for good: stored documents name it), the operation of the contract that
  answers the data (a GET), a description for whoever writes a document,
  and the JSON Schema of the parameters. They are the operation's, by
  their names there (all it requires), and what says how the block shows
  the answer; the object is closed (`additionalProperties: false`). It
  holds ids and choices, never data. A commit that adds a block of another
  kind or with other parameters is refused (`liveblocks.go`); one a
  document has already stays.
- **Web**: a `LiveBlockPart` in the feature's manifest (`liveBlocks`):
  `kind`, `label` (the i18n key of its name), `sealed` where it also serves
  end-to-end encrypted conversations, `accepts(params)`, `Block`
  with the data and `Settings`, the dialog that asks for the parameters.
  `Block` reads the data by the feature's own queries, so with the
  reader's rights, shows its loading, empty and refused states, and
  updates by the feature's realtime keys. The document draws the frame:
  the name, changing, removing, the insert menu, and that a module is
  switched off.
- `listLiveBlocks` answers the kinds with their schemas and whether the
  module of each is on. In Markdown a block is a link named after its
  operation: `[listChannelEntries](<aiyori:live/entries?channelId=…>)`.
- `internal/app/liveblocks_test.go` holds each kind to the contract.
