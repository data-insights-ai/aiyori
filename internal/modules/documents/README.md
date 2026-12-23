# documents

The documents of a conversation, which several people write at once
([Record, documents and polls](../../../docs/explanation/documents-and-polls.md),
"Documents" and "Writing together"; ADR 0038). Each has a message of its
own, whose thread is where people talk about it.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with creating, reading, renaming and deleting, the commits (`commits.go`: `Send`, `Commits`), who is where in a document (`carets.go`), the policy (`policy.go`), a person's data (`personal.go`), ports in `ports.go` (`Store`, `Chat`, `Limiter`, `Accounts`, `Audit`), errors and events |
| `internal/engine/` | a document's text: applies a commit's steps, moves them over the commits since, checks them against `schema.json` (the web editor's) and writes Markdown; knows no person and no store |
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
- Erasing a person drops their name from documents and commits; the text
  stays, as a channel's messages do.
