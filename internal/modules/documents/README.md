# documents

The documents of a conversation, which several people write at once
([Record, documents and polls](../../../docs/explanation/documents-and-polls.md),
"Documents" and "Writing together"; ADR 0038). Each has a message of its
own, whose thread is where people talk about it.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with reading, renaming and deleting, creating one with or without a text or a sealed one (`creating.go`), the commits (`commits.go`: `Send`, `Commits`), the versions kept, their restore, the mentions a version adds and the workflow runs it came from (`versions.go`), the comments (`comments.go`), the sealed documents of encrypted conversations (`sealed.go`), the edits by blocks and Markdown (`edits.go`), whether automation's are in effect (`autonomy.go`), its suggestions, marks and undo (`suggestions.go`), where comments, edits and people stand (`places.go`), what chat's search finds (`search.go`: `IndexTexts`, `FindTexts`; `index.go`), the policy (`policy.go`), the kinds of live block (`liveblocks.go`), the document a channel shows first (`channeldocument.go`), retention, a demo visitor's documents and the names an erasure drops (`retention.go`), what legal holds cover and their export (`held.go`), a person's data (`personal.go`), ports in `ports.go` (`Store`, `Chat`, `Limiter`, `Accounts`, `Audit`) and `held.go` (`Records`), errors and events (`documents.go`) |
| `internal/engine/` | a document's text: applies a commit's steps, moves them over the commits since, checks them against `schema.json` (the web editor's), moves a comment's range over them, writes and reads Markdown and changes named blocks (`blocks.go`); knows no person and no store |
| `internal/postgres/` | `Store` on the schema `documents`; migrations, its logins' rights (`rights.txt`, `rights-work.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/documents.yaml` (tag `channel-documents`; `documents` is a person's own Google files) and the module's personal data (`Personal`: `documents`, `documentChanges`, `documentVersions`, `documentEdits`, `StageData`) and its part of a hold's export (`Held`: `documents-NNNNN.jsonl`) |
| `internal/tools/` | the documents as the assistants' tools (`module.AssistantTool`, `Inside`) and the MCP server's, one spec; creating one in a channel from a direct conversation (`elsewhere.go`) |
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
- Chat refuses to delete a live document's message and leaves its thread
  out of its own retention (`chat.Attached`, which the service
  implements); deleting the document takes the thread along.
- Retention (`Expire`): a document nobody changed for the period goes as a
  whole; of the others versions follow the period, and commits it or
  `CommitsKept`, always the oldest first. The newest version stays, and so
  do commits `SaveVersions` has not seen.
- What a legal hold covers (`held`) stays whole, and `Delete` refuses it
  (`ErrKept`). Every removal locks the document (`Store.Lock`), then the
  holds (`Store.LockHolds`), then its messages, in this order. A removal
  of the thread asks the holds again once its first message is locked
  (`Records.LockThread`), before anything goes: a reply may be under way.
- Every change sends `document.changed` with identifiers, the version and
  what changed to the conversation's topic; a client fetches the commits
  after its own. `document.caret` goes the way typing does
  (`presence.Tell`): at once, not stored, once a second at most.
- `SaveVersions`, a round of the module, keeps the whole text once edits
  pause for two minutes and after 200 commits or 2 MiB of steps; a restore
  keeps the text it replaces.
  With a version go the mentions written since the last one, each in the
  name of who wrote it (`messages.MentionWithin`).
- A version kept is also told to the modules, once, as `document.saved`
  (`module.Provides.Emits`, on the server topic): with the highest depth of
  the workflow runs that wrote in it, and with the workflow when all its
  commits are one's (`versions.go`). A commit keeps its run as
  `NewCommit.Cause`, which no client sends.
- A comment is a reply in the document's thread with a range. Its range is
  stored at the version it was moved to last: each kept version moves all
  of them, a read moves them over the few commits since.
- `IndexTexts`, a round of the module, writes what the search finds a
  changed document by (`index.go`, `documents.words`): its folded words and
  the texts of its title and blocks. `FindTexts`, chat's `search.Texts`,
  ranks by them in the store, in the api and in the work role, and looks
  at the text of only a few documents that changed since. A document that
  cannot be indexed waits behind the others (`IndexFailed`). It checks no caller: the search does.
- A channel has one channel document at most (a unique index). Opening it
  first creates it with the default layout. Nobody deletes it, they put
  another in its place; retention prunes its history and leaves its text,
  message and thread. `channel_document_until` says when it was replaced:
  from then the period counts.
- Automation's edits hold text: retention removes them as it does versions,
  and a hold's export has them. While a hold covers the document, an edit
  that is undone, written over or past the limit is only marked `removed`
  and a rejected suggestion keeps its text; both go with the next sweep
  after the release (`Service.removeEdits`).
- An edit by blocks names them by what they read (`Doc.Outline`). A
  person's is their commit. Automation's is kept in `edits` with the blocks
  it replaced: in effect it is marked while a block reads as written and
  can be undone; as a suggestion it waits in `listProposals`, and
  accepting it names what was shown (`EditView.Digest`). Whoever writes it
  locks the document first. Its places
  move as a comment's do. `Service.Edit` and `CreateDocument` take a `Run`
  that says for whom, from what material and of which workflow run.
- Erasing a person drops their name from documents, commits, versions and edits; the text
  stays, as a channel's messages do. A held document keeps the name;
  `ForgetErased` drops it once no hold covers it.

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
  group's current epoch (`chat.Seal`), whose envelope says in clear what
  the request does (`NewEntry.belongs`), and no commit while members hold
  different texts (`document-unsettled`). The other write operations refuse
  a sealed document, and agents seal nothing.
- Nothing of the server reads one (`Legible`): `Edit`, `Undo` and the
  decisions on suggestions refuse it, `Edits` and `Waiting` list none,
  `internal/tools` offers nothing in its conversation, and the search's
  index leaves it out (`Store.Unindexed`, `Store.SetIndex`).
- Its versions are the snapshots. `MarkDue` asks the devices for another
  half a retention period after the last; `Store.Prune` deletes what a
  later snapshot covers.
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
  kind, with other parameters or past the limit (`MaxLiveBlocks`, or the
  kind's own `Most`) is refused (`liveblocks.go`); one a
  document has already stays.
- **Web**: a part in the feature's manifest (`liveBlocks`, typed in
  `web/src/features/slots/parts.ts`): the kind, the i18n key of its
  name, whether it also serves end-to-end encrypted conversations
  (`sealed`), which parameters it accepts, the component that shows the data
  and the dialog that asks for the parameters. The component reads the
  data by the feature's own queries, so with the reader's rights, shows
  its loading, empty and refused states, and updates by the feature's
  realtime keys. The document draws the frame: the name, changing,
  removing, the insert menu, and that a module is switched off; it loads a
  block once it comes into view.
- `listLiveBlocks` answers the kinds with their schemas and whether the
  module of each is on. In Markdown a block is a link named after its
  operation: `[listChannelEntries](<aiyori:live/entries?channelId=…>)`.
- `internal/app/liveblocks_test.go` holds each kind to the contract.
